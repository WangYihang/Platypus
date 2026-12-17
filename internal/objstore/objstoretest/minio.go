// Package objstoretest holds the object store contract suite and a
// MinIO harness, so every backend (and every package storing objects)
// is tested the same way on the local filesystem and on S3.
//
// S3 tests get their bucket from, in order:
//
//  1. PLATYPUS_TEST_S3_URL, e.g. http://minioadmin:minioadmin@127.0.0.1:9000/platypus-test
//     (path-style; the bucket is created when missing);
//  2. a throwaway MinIO container (MinIOImage) when `docker info`
//     works;
//  3. otherwise the test FAILS, naming the ways out, like the
//     PostgreSQL harness (#423): the phase-2 multi-replica tests must
//     not pass by skipping. PLATYPUS_SKIP_S3=1 opts out explicitly and
//     skips with a loud warning.
//
// A package using S3 must call Main from its TestMain so the container
// is removed afterwards.
package objstoretest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/WangYihang/Platypus/internal/objstore"
)

// MinIOImage is the pinned MinIO server image the harness starts. The
// upstream minio/minio image is no longer published on Docker Hub; this
// is the maintained community build of the same server. Override with
// PLATYPUS_TEST_MINIO_IMAGE.
const MinIOImage = "pgsty/minio:RELEASE.2026-08-04T00-00-00Z"

// Environment variables the harness reads.
const (
	EnvS3URL      = "PLATYPUS_TEST_S3_URL"
	EnvSkip       = "PLATYPUS_SKIP_S3"
	EnvMinIOImage = "PLATYPUS_TEST_MINIO_IMAGE"
	// EnvRequired is accepted and ignored: a missing S3 service always
	// fails now unless EnvSkip is set.
	EnvRequired = "PLATYPUS_TEST_S3_REQUIRED"
)

// bucketReadyWait bounds the wait for a fresh MinIO to accept bucket
// calls: /minio/health/ready can answer 200 while S3 calls still get
// "Server not initialized yet".
const bucketReadyWait = 60 * time.Second

const (
	testUser   = "platypus"
	testSecret = "platypus-test-secret"
	testBucket = "platypus-test"
)

var (
	once      sync.Once
	target    *s3Target
	targetErr error
	container string
)

type s3Target struct {
	endpoint, user, secret, bucket string
}

// Main runs the package's tests, then removes the MinIO container if
// one was started. Use it as `func TestMain(m *testing.M) { objstoretest.Main(m) }`.
func Main(m *testing.M) {
	code := m.Run()
	Cleanup()
	os.Exit(code)
}

// Cleanup removes the MinIO container if one was started, for a TestMain
// that does more than Main.
func Cleanup() {
	if container != "" {
		_ = exec.Command("docker", "rm", "-f", container).Run() //nolint:gosec // G204: id from docker run
	}
}

// Skipped reports whether S3 tests are switched off (PLATYPUS_SKIP_S3=1
// and no PLATYPUS_TEST_S3_URL).
func Skipped() bool { return os.Getenv(EnvSkip) == "1" && os.Getenv(EnvS3URL) == "" }

// SkipWarning is what a skipped S3 test (and `task test`) prints.
func SkipWarning() string {
	return "WARNING: " + EnvSkip + "=1: the S3 (MinIO) tests are NOT running, including the multi-replica " +
		"and rolling-upgrade tests; object-store and cluster changes may break unnoticed. " +
		"Unset it where Docker or " + EnvS3URL + " is available."
}

func noService(err error) string {
	return fmt.Sprintf("FAIL: the S3 tests need an S3 service, but none is available: %v. "+
		"Make `docker info` work (the harness starts %s itself), set %s, or opt out with %s=1.",
		err, MinIOImage, EnvS3URL, EnvSkip)
}

// S3 returns an S3 store on the test bucket under a fresh prefix. With
// no S3 service the test fails, unless PLATYPUS_SKIP_S3=1 skips it.
func S3(t testing.TB) *objstore.S3 {
	t.Helper()
	if Skipped() {
		t.Skip(SkipWarning())
	}
	once.Do(func() { target, targetErr = resolveTarget() })
	if targetErr != nil {
		t.Fatal(noService(targetErr))
	}
	var b [6]byte
	_, _ = rand.Read(b[:])
	s, err := objstore.NewS3(objstore.S3Config{
		Endpoint: target.endpoint, Bucket: target.bucket, PathStyle: true,
		Prefix:      "t-" + hex.EncodeToString(b[:]),
		AccessKeyID: target.user, SecretAccessKey: target.secret,
	})
	if err != nil {
		t.Fatalf("s3 store: %v", err)
	}
	return s
}

// Endpoint returns the S3 service the harness uses (for tests that
// build their own configuration), failing or skipping like S3 when
// there is none.
func Endpoint(t testing.TB) (endpoint, user, secret, bucket string) {
	t.Helper()
	_ = S3(t)
	return target.endpoint, target.user, target.secret, target.bucket
}

func resolveTarget() (*s3Target, error) {
	var tg *s3Target
	var err error
	if raw := os.Getenv(EnvS3URL); raw != "" {
		tg, err = parseTarget(raw)
	} else {
		tg, err = startMinIO()
	}
	if err != nil {
		return nil, err
	}
	return tg, ensureBucket(tg)
}

func parseTarget(raw string) (*s3Target, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User == nil {
		return nil, fmt.Errorf("%s=%q: want http(s)://user:secret@host:port/bucket", EnvS3URL, raw)
	}
	secret, _ := u.User.Password()
	bucket := strings.Trim(u.Path, "/")
	if bucket == "" {
		bucket = testBucket
	}
	return &s3Target{endpoint: u.Scheme + "://" + u.Host, user: u.User.Username(), secret: secret, bucket: bucket}, nil
}

func startMinIO() (*s3Target, error) {
	if _, err := exec.LookPath("docker"); err != nil {
		return nil, fmt.Errorf("docker not found")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "docker", "info").CombinedOutput(); err != nil {
		return nil, fmt.Errorf("docker info failed: %s", firstLine(out, err))
	}
	image := os.Getenv(EnvMinIOImage)
	if image == "" {
		image = MinIOImage
	}
	out, err := exec.CommandContext(ctx, "docker", "run", "-d", "--rm", "-p", "127.0.0.1::9000", //nolint:gosec // G204: fixed args + pinned image
		"-e", "MINIO_ROOT_USER="+testUser, "-e", "MINIO_ROOT_PASSWORD="+testSecret,
		image, "server", "/data").CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("docker run %s: %s", image, firstLine(out, err))
	}
	container = strings.TrimSpace(string(out))
	out, err = exec.CommandContext(ctx, "docker", "port", container, "9000/tcp").Output() //nolint:gosec // G204: id from docker run
	if err != nil {
		return nil, fmt.Errorf("docker port: %w", err)
	}
	hostPort := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	tg := &s3Target{endpoint: "http://" + hostPort, user: testUser, secret: testSecret, bucket: testBucket}
	return tg, waitReady(ctx, tg.endpoint+"/minio/health/ready")
}

func waitReady(ctx context.Context, u string) error {
	for {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("minio not ready: %w", ctx.Err())
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func ensureBucket(tg *s3Target) error {
	host := strings.TrimPrefix(strings.TrimPrefix(tg.endpoint, "http://"), "https://")
	c, err := minio.New(host, &minio.Options{
		Creds:  credentials.NewStaticV4(tg.user, tg.secret, ""),
		Secure: strings.HasPrefix(tg.endpoint, "https://"),
	})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), bucketReadyWait)
	defer cancel()
	// A MinIO that just started may answer "Server not initialized yet"
	// (or refuse connections) for a while: retry with backoff.
	delay := 100 * time.Millisecond
	for {
		err = makeBucket(ctx, c, tg.bucket)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("bucket %s not usable after %s: %w", tg.bucket, bucketReadyWait, err)
		case <-time.After(delay):
		}
		delay = min(2*delay, 2*time.Second)
	}
}

func makeBucket(ctx context.Context, c *minio.Client, bucket string) error {
	ok, err := c.BucketExists(ctx, bucket)
	if err != nil {
		return err
	}
	if ok {
		return nil
	}
	err = c.MakeBucket(ctx, bucket, minio.MakeBucketOptions{})
	if err != nil && minio.ToErrorResponse(err).Code == "BucketAlreadyOwnedByYou" {
		return nil
	}
	return err
}

func firstLine(out []byte, err error) string {
	s := strings.TrimSpace(string(out))
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if s == "" {
		return err.Error()
	}
	return s
}
