package objstore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// s3PartSize is the multipart chunk size. A Put of unknown length
// holds one chunk in memory at a time; a Put from a file (io.ReaderAt)
// of known length holds none.
const s3PartSize = 16 << 20

// metaSHA256 is the user-metadata key PutOptions.SHA256 is stored under
// (sent as x-amz-meta-sha256).
const metaSHA256 = "Sha256"

// S3Config configures the S3 backend.
type S3Config struct {
	// Endpoint is the service URL (https://s3.eu-west-1.amazonaws.com,
	// http://minio:9000, https://<account>.r2.cloudflarestorage.com) or
	// a bare host[:port], which means https. Empty is AWS S3.
	Endpoint string
	// Region is the bucket region. Empty lets the client discover it
	// (AWS) or use us-east-1 (most S3-compatible services).
	Region string
	// Bucket must exist; the server does not create it.
	Bucket string
	// Prefix is prepended to every key, so one bucket can hold several
	// deployments (e.g. "platypus/prod/"). A trailing "/" is added.
	Prefix string
	// PathStyle forces path-style requests (http://host/bucket/key),
	// which MinIO and most self-hosted services need. Off uses the
	// client's default (virtual-hosted style where the endpoint allows).
	PathStyle bool
	// AccessKeyID and SecretAccessKey are static credentials. Both
	// empty falls back to the standard AWS chain: AWS_* environment
	// variables, the shared credentials file, then the instance /
	// pod identity (EC2, ECS, EKS IRSA).
	AccessKeyID     string
	SecretAccessKey string
	// Transport overrides the HTTP transport (tests).
	Transport http.RoundTripper
}

// S3 is a Store over an S3-compatible bucket.
type S3 struct {
	client *minio.Client
	bucket string
	prefix string
}

var (
	_ Store     = (*S3)(nil)
	_ Presigner = (*S3)(nil)
)

// NewS3 builds the client. It does not contact the service; call
// Check for that.
func NewS3(cfg S3Config) (*S3, error) {
	if cfg.Bucket == "" {
		return nil, errors.New("objstore: s3 bucket is empty")
	}
	host, secure, err := parseEndpoint(cfg.Endpoint)
	if err != nil {
		return nil, err
	}
	lookup := minio.BucketLookupAuto
	if cfg.PathStyle {
		lookup = minio.BucketLookupPath
	}
	client, err := minio.New(host, &minio.Options{
		Creds:        s3Credentials(cfg),
		Secure:       secure,
		Region:       cfg.Region,
		BucketLookup: lookup,
		Transport:    cfg.Transport,
	})
	if err != nil {
		return nil, fmt.Errorf("objstore: s3 client: %w", err)
	}
	return &S3{client: client, bucket: cfg.Bucket, prefix: normPrefix(cfg.Prefix)}, nil
}

func s3Credentials(cfg S3Config) *credentials.Credentials {
	if cfg.AccessKeyID != "" || cfg.SecretAccessKey != "" {
		return credentials.NewStaticV4(cfg.AccessKeyID, cfg.SecretAccessKey, "")
	}
	return credentials.NewChainCredentials([]credentials.Provider{
		&credentials.EnvAWS{},
		&credentials.FileAWSCredentials{},
		&credentials.IAM{},
	})
}

// parseEndpoint turns Endpoint into minio's host + secure pair.
func parseEndpoint(endpoint string) (host string, secure bool, err error) {
	if endpoint == "" {
		return "s3.amazonaws.com", true, nil
	}
	if !strings.Contains(endpoint, "://") {
		return endpoint, true, nil
	}
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", false, fmt.Errorf("objstore: s3 endpoint %q: %w", endpoint, err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || (u.Path != "" && u.Path != "/") {
		return "", false, fmt.Errorf("objstore: s3 endpoint %q: want http(s)://host[:port] with no path", endpoint)
	}
	return u.Host, u.Scheme == "https", nil
}

func normPrefix(p string) string {
	p = strings.Trim(p, "/")
	if p == "" {
		return ""
	}
	return p + "/"
}

// Backend is BackendS3.
func (s *S3) Backend() string { return BackendS3 }

// Bucket is the configured bucket.
func (s *S3) Bucket() string { return s.bucket }

// Check verifies the bucket exists and the credentials can see it.
func (s *S3) Check(ctx context.Context) error {
	ok, err := s.client.BucketExists(ctx, s.bucket)
	if err != nil {
		return fmt.Errorf("objstore: s3 bucket %s: %w", s.bucket, err)
	}
	if !ok {
		return fmt.Errorf("objstore: s3 bucket %s does not exist; create it first", s.bucket)
	}
	return nil
}

func (s *S3) name(key string) (string, error) {
	if err := CheckKey(key); err != nil {
		return "", err
	}
	return s.prefix + key, nil
}

// Put uploads r: one PUT up to s3PartSize, a multipart upload above
// that or when size is unknown. A failed multipart upload is aborted.
func (s *S3) Put(ctx context.Context, key string, r io.Reader, size int64, opts PutOptions) (Info, error) {
	name, err := s.name(key)
	if err != nil {
		return Info{}, err
	}
	po := minio.PutObjectOptions{
		ContentType: opts.ContentType,
		PartSize:    s3PartSize,
		NumThreads:  2,
	}
	if opts.SHA256 != "" {
		po.UserMetadata = map[string]string{metaSHA256: opts.SHA256}
	}
	up, err := s.client.PutObject(ctx, s.bucket, name, r, size, po)
	if err != nil {
		return Info{}, fmt.Errorf("objstore: put %s: %w", key, err)
	}
	if size >= 0 && up.Size != size {
		return Info{}, fmt.Errorf("objstore: put %s: stored %d bytes, want %d", key, up.Size, size)
	}
	return Info{Key: key, Size: up.Size, ModTime: up.LastModified, ContentType: opts.ContentType, SHA256: opts.SHA256}, nil
}

// Get opens key. The object's metadata is fetched before returning so
// a missing key fails here rather than on the first Read.
func (s *S3) Get(ctx context.Context, key string, rng *Range) (io.ReadCloser, Info, error) {
	name, err := s.name(key)
	if err != nil {
		return nil, Info{}, err
	}
	info, err := s.Stat(ctx, key)
	if err != nil {
		return nil, Info{}, err
	}
	gopts, empty, err := rangeOptions(info.Size, rng)
	if err != nil {
		return nil, Info{}, fmt.Errorf("objstore: get %s: %w", key, err)
	}
	if empty {
		return io.NopCloser(strings.NewReader("")), info, nil
	}
	obj, err := s.client.GetObject(ctx, s.bucket, name, gopts)
	if err != nil {
		return nil, Info{}, s.wrap(key, err)
	}
	return obj, info, nil
}

// rangeOptions maps rng onto a Range header over an object of size
// bytes. empty reports a range that selects nothing.
func rangeOptions(size int64, rng *Range) (opts minio.GetObjectOptions, empty bool, err error) {
	if rng == nil {
		return opts, false, nil
	}
	if rng.Offset < 0 || rng.Offset > size {
		return opts, false, fmt.Errorf("range offset %d outside 0..%d", rng.Offset, size)
	}
	end := size
	if rng.Length >= 0 && rng.Offset+rng.Length < size {
		end = rng.Offset + rng.Length
	}
	if end <= rng.Offset {
		return opts, true, nil
	}
	return opts, false, opts.SetRange(rng.Offset, end-1)
}

// Stat describes key.
func (s *S3) Stat(ctx context.Context, key string) (Info, error) {
	name, err := s.name(key)
	if err != nil {
		return Info{}, err
	}
	oi, err := s.client.StatObject(ctx, s.bucket, name, minio.StatObjectOptions{})
	if err != nil {
		return Info{}, s.wrap(key, err)
	}
	return s.info(key, oi), nil
}

func (s *S3) info(key string, oi minio.ObjectInfo) Info {
	info := Info{Key: key, Size: oi.Size, ModTime: oi.LastModified, ContentType: oi.ContentType}
	for k, v := range oi.UserMetadata {
		if strings.EqualFold(k, metaSHA256) || strings.EqualFold(k, "X-Amz-Meta-"+metaSHA256) {
			info.SHA256 = v
		}
	}
	return info
}

// Delete removes key. S3 treats a missing key as success already.
func (s *S3) Delete(ctx context.Context, key string) error {
	name, err := s.name(key)
	if err != nil {
		return err
	}
	if err := s.client.RemoveObject(ctx, s.bucket, name, minio.RemoveObjectOptions{}); err != nil {
		return s.wrap(key, err)
	}
	return nil
}

// List pages through the bucket under prefix.
func (s *S3) List(ctx context.Context, prefix string, fn func(Info) error) error {
	if err := checkPrefix(prefix); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel() // stops the listing goroutine when fn bails out
	for oi := range s.client.ListObjects(ctx, s.bucket, minio.ListObjectsOptions{
		Prefix: s.prefix + prefix, Recursive: true, WithMetadata: true,
	}) {
		if oi.Err != nil {
			return fmt.Errorf("objstore: list %q: %w", prefix, oi.Err)
		}
		key := strings.TrimPrefix(oi.Key, s.prefix)
		if CheckKey(key) != nil {
			continue // not ours (e.g. "dir/" markers)
		}
		if err := fn(s.info(key, oi)); err != nil {
			return err
		}
	}
	return nil
}

// PresignGet signs a GET URL for key.
func (s *S3) PresignGet(ctx context.Context, key string, ttl time.Duration, as SentAs) (string, error) {
	name, err := s.name(key)
	if err != nil {
		return "", err
	}
	params := url.Values{}
	if as.Filename != "" {
		params.Set("response-content-disposition", `attachment; filename="`+strings.ReplaceAll(as.Filename, `"`, "")+`"`)
	}
	if as.Type != "" {
		params.Set("response-content-type", as.Type)
	}
	if as.Encoding != "" {
		params.Set("response-content-encoding", as.Encoding)
	}
	u, err := s.client.PresignedGetObject(ctx, s.bucket, name, ttl, params)
	if err != nil {
		return "", fmt.Errorf("objstore: presign %s: %w", key, err)
	}
	return u.String(), nil
}

func (s *S3) wrap(key string, err error) error {
	resp := minio.ToErrorResponse(err)
	if resp.Code == minio.NoSuchKey || resp.StatusCode == http.StatusNotFound && resp.Code != minio.NoSuchBucket {
		return notExist(key)
	}
	return fmt.Errorf("objstore: %s: %w", key, err)
}
