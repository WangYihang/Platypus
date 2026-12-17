package config_test

import (
	"strings"
	"testing"
)

func TestObjectsSettings(t *testing.T) {
	idFile := writeTemp(t, "id", "AKIDEXAMPLE\n")
	secretFile := writeTemp(t, "secret", "s3cr3t\n")
	opts, err := parseFromEnv(t, map[string]string{
		"PLATYPUS_EXTERNAL_ADDR":                     "a:1",
		"PLATYPUS_CA_KEK":                            testKEK,
		"PLATYPUS_OBJECTS_BACKEND":                   "s3",
		"PLATYPUS_OBJECTS_S3_ENDPOINT":               "http://minio:9000",
		"PLATYPUS_OBJECTS_S3_BUCKET":                 "platypus",
		"PLATYPUS_OBJECTS_S3_PATH_STYLE":             "true",
		"PLATYPUS_OBJECTS_S3_ACCESS_KEY_ID_FILE":     idFile,
		"PLATYPUS_OBJECTS_S3_SECRET_ACCESS_KEY_FILE": secretFile,
		"PLATYPUS_OBJECTS_PRESIGN_TTL":               "10m",
	})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	s3 := opts.ObjectsConfig().S3
	if opts.ObjectsConfig().Backend != "s3" || s3.Bucket != "platypus" || !s3.PathStyle ||
		s3.AccessKeyID != "AKIDEXAMPLE" || s3.SecretAccessKey != "s3cr3t" || opts.ObjectsPresignTTL.Minutes() != 10 {
		t.Fatalf("objects config = %+v", opts.ObjectsConfig())
	}
	if opts.ObjectsConfig().LocalRoot != opts.DataDir {
		t.Error("local backend not rooted at the data dir")
	}
}

func TestObjectsValidation(t *testing.T) {
	cases := map[string]struct {
		env  map[string]string
		want string
	}{
		"no bucket":       {map[string]string{"PLATYPUS_OBJECTS_BACKEND": "s3"}, "--objects-s3-bucket"},
		"half creds":      {map[string]string{"PLATYPUS_OBJECTS_BACKEND": "s3", "PLATYPUS_OBJECTS_S3_BUCKET": "b", "PLATYPUS_OBJECTS_S3_ACCESS_KEY_ID": "x"}, "set together"},
		"endpoint path":   {map[string]string{"PLATYPUS_OBJECTS_BACKEND": "s3", "PLATYPUS_OBJECTS_S3_BUCKET": "b", "PLATYPUS_OBJECTS_S3_ENDPOINT": "https://h/bucket"}, "--objects-s3-endpoint"},
		"presign too big": {map[string]string{"PLATYPUS_OBJECTS_PRESIGN_TTL": "200h"}, "--objects-presign-ttl"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			env := map[string]string{"PLATYPUS_EXTERNAL_ADDR": "a:1", "PLATYPUS_CA_KEK": testKEK}
			for k, v := range c.env {
				env[k] = v
			}
			_, err := parseFromEnv(t, env)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want one naming %s", err, c.want)
			}
		})
	}
}
