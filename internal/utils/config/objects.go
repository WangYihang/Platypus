package config

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/objstore"
)

// maxPresignTTL caps --objects-presign-ttl at SigV4's 7-day limit.
const maxPresignTTL = 7 * 24 * time.Hour

// ObjectsConfig is the object store configuration: the local backend
// is rooted at --data-dir, so object keys are the data-dir paths the
// server has always used.
func (o *Options) ObjectsConfig() objstore.Config {
	return objstore.Config{
		Backend:   o.ObjectsBackend,
		LocalRoot: o.DataDir,
		S3:        o.ObjectsS3Config(),
	}
}

// ObjectsS3Config is the S3 part of the object store configuration,
// whatever --objects-backend says (objects migrate copies to it while
// the server still runs on local).
func (o *Options) ObjectsS3Config() objstore.S3Config {
	return objstore.S3Config{
		Endpoint:        o.ObjectsS3Endpoint,
		Region:          o.ObjectsS3Region,
		Bucket:          o.ObjectsS3Bucket,
		Prefix:          o.ObjectsS3Prefix,
		PathStyle:       o.ObjectsS3PathStyle,
		AccessKeyID:     o.ObjectsS3AccessKeyID,
		SecretAccessKey: o.ObjectsS3SecretAccessKey,
	}
}

func (o *Options) validateObjects() error {
	var errs []error
	switch o.ObjectsBackend {
	case "", objstore.BackendLocal:
	case objstore.BackendS3:
		errs = append(errs, o.ValidateS3())
	default:
		errs = append(errs, fmt.Errorf("--objects-backend (PLATYPUS_OBJECTS_BACKEND) %q: must be local or s3", o.ObjectsBackend))
	}
	if o.ObjectsPresignTTL < 0 || o.ObjectsPresignTTL > maxPresignTTL {
		errs = append(errs, fmt.Errorf("--objects-presign-ttl (PLATYPUS_OBJECTS_PRESIGN_TTL) %s: must be between 0 and 168h", o.ObjectsPresignTTL))
	}
	return errors.Join(errs...)
}

// ValidateS3 checks the S3 settings (also used by objects migrate,
// which needs them while the backend is still local).
func (o *Options) ValidateS3() error {
	var errs []error
	if strings.TrimSpace(o.ObjectsS3Bucket) == "" {
		errs = append(errs, errors.New("--objects-s3-bucket (PLATYPUS_OBJECTS_S3_BUCKET) must be set for the s3 object backend"))
	}
	if e := o.ObjectsS3Endpoint; e != "" && strings.Contains(e, "://") {
		if u, err := url.Parse(e); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || strings.Trim(u.Path, "/") != "" {
			errs = append(errs, fmt.Errorf("--objects-s3-endpoint (PLATYPUS_OBJECTS_S3_ENDPOINT) %q: must be http(s)://host[:port] with no path, or a bare host[:port]", e))
		}
	}
	if (o.ObjectsS3AccessKeyID == "") != (o.ObjectsS3SecretAccessKey == "") {
		errs = append(errs, errors.New("--objects-s3-access-key-id and --objects-s3-secret-access-key (or their _FILE variants) must be set together; leave both empty to use the AWS credential chain"))
	}
	return errors.Join(errs...)
}
