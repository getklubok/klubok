package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBlobKeys(t *testing.T) {
	hash := strings.Repeat("ab", 32)
	otherHash := strings.Repeat("cd", 32)

	tests := []struct {
		name string
		got  string
		want string
	}{
		{
			name: "Should build original key from hash and extension",
			got:  OriginalKey(hash, "png"),
			want: "aba/" + hash + ".orig.png",
		},
		{
			name: "Should build full key from hash and extension",
			got:  FullKey(hash, "jpg"),
			want: "aba/" + hash + ".full.jpg",
		},
		{
			name: "Should build a different key for a different hash",
			got:  OriginalKey(otherHash, "png"),
			want: "cdc/" + otherHash + ".orig.png",
		},
		{
			name: "Should build a different key for a different extension",
			got:  OriginalKey(hash, "jpg"),
			want: "aba/" + hash + ".orig.jpg",
		},
		{
			name: "Should not shard empty hash",
			got:  blobKey("", "orig", "png"),
			want: ".orig.png",
		},
		{
			name: "Should not shard hash shorter than shard length",
			got:  blobKey("ab", "orig", "png"),
			want: "ab.orig.png",
		},
		{
			name: "Should shard hash of shard length",
			got:  blobKey("abc", "orig", "png"),
			want: "abc/abc.orig.png",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.got)
		})
	}
}

func TestLocal(t *testing.T) {
	key := OriginalKey(strings.Repeat("ab", 32), "png")

	tests := []struct {
		name string
		run  func(t *testing.T, s *local)
	}{
		{
			name: "Should put and open object",
			run: func(t *testing.T, s *local) {
				t.Helper()

				ctx := t.Context()
				payload := []byte("image-bytes")

				require.NoError(t, s.Put(ctx, key, bytes.NewReader(payload), int64(len(payload)), "image/png"))

				r, size, err := s.Open(ctx, key)
				require.NoError(t, err)
				t.Cleanup(func() { require.NoError(t, r.Close()) })

				got, err := io.ReadAll(r)
				require.NoError(t, err)

				assert.Equal(t, payload, got)
				assert.Equal(t, int64(len(payload)), size)
			},
		},
		{
			name: "Should overwrite object by the same key",
			run: func(t *testing.T, s *local) {
				t.Helper()

				ctx := t.Context()
				first := []byte("first")
				second := []byte("second")

				require.NoError(t, s.Put(ctx, key, bytes.NewReader(first), int64(len(first)), "image/png"))
				require.NoError(t, s.Put(ctx, key, bytes.NewReader(second), int64(len(second)), "image/png"))

				r, size, err := s.Open(ctx, key)
				require.NoError(t, err)
				t.Cleanup(func() { require.NoError(t, r.Close()) })

				got, err := io.ReadAll(r)
				require.NoError(t, err)

				assert.Equal(t, second, got)
				assert.Equal(t, int64(len(second)), size)
			},
		},
		{
			name: "Should delete object",
			run: func(t *testing.T, s *local) {
				t.Helper()

				ctx := t.Context()
				payload := []byte("image-bytes")

				require.NoError(t, s.Put(ctx, key, bytes.NewReader(payload), int64(len(payload)), "image/png"))
				require.NoError(t, s.Delete(ctx, key))

				_, _, err := s.Open(ctx, key)
				require.ErrorIs(t, err, ErrNotFound)
			},
		},
		{
			name: "Should delete absent object repeatedly",
			run: func(t *testing.T, s *local) {
				t.Helper()

				require.NoError(t, s.Delete(t.Context(), key))
				require.NoError(t, s.Delete(t.Context(), key))
			},
		},
		{
			name: "Should return ErrNotFound for absent object",
			run: func(t *testing.T, s *local) {
				t.Helper()

				_, _, err := s.Open(t.Context(), key)
				require.ErrorIs(t, err, ErrNotFound)
			},
		},
		{
			name: "Should reject size mismatch and leave no temp files",
			run: func(t *testing.T, s *local) {
				t.Helper()

				payload := []byte("image-bytes")

				err := s.Put(t.Context(), key, bytes.NewReader(payload), int64(len(payload)+1), "image/png")
				require.ErrorContains(t, err, "size mismatch")

				_, _, err = s.Open(t.Context(), key)
				require.ErrorIs(t, err, ErrNotFound)
				assert.Empty(t, tempFiles(t, s.root))
			},
		},
		{
			name: "Should reject read error and leave no temp files",
			run: func(t *testing.T, s *local) {
				t.Helper()

				err := s.Put(t.Context(), key, iotest.ErrReader(errors.New("read failed")), 100, "image/png")
				require.ErrorContains(t, err, "write temp file")

				_, _, err = s.Open(t.Context(), key)
				require.ErrorIs(t, err, ErrNotFound)
				assert.Empty(t, tempFiles(t, s.root))
			},
		},
		{
			name: "Should store and open zero size object",
			run: func(t *testing.T, s *local) {
				t.Helper()

				require.NoError(t, s.Put(t.Context(), key, bytes.NewReader(nil), 0, "image/png"))

				r, size, err := s.Open(t.Context(), key)
				require.NoError(t, err)
				t.Cleanup(func() { require.NoError(t, r.Close()) })

				got, err := io.ReadAll(r)
				require.NoError(t, err)

				assert.Empty(t, got)
				assert.Zero(t, size)
			},
		},
		{
			name: "Should reject key escaping the storage root",
			run: func(t *testing.T, s *local) {
				t.Helper()

				escape := "../escape.png"

				require.ErrorIs(t, s.Put(t.Context(), escape, bytes.NewReader([]byte("x")), 1, "image/png"), ErrInvalidKey)
				_, _, err := s.Open(t.Context(), escape)
				require.ErrorIs(t, err, ErrInvalidKey)
				require.ErrorIs(t, s.Delete(t.Context(), escape), ErrInvalidKey)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, err := newLocal(t.TempDir())
			require.NoError(t, err)

			tt.run(t, s)
		})
	}
}

func TestNew(t *testing.T) {
	tests := []struct {
		name           string
		cfgFunc        func(t *testing.T) Config
		wantErrContain string
		check          func(t *testing.T, cfg Config)
	}{
		{
			name: "Should create local storage",
			cfgFunc: func(t *testing.T) Config {
				t.Helper()

				return Config{Provider: "local", Local: Local{Path: filepath.Join(t.TempDir(), "nested", "storage")}}
			},
			check: func(t *testing.T, cfg Config) {
				t.Helper()

				info, err := os.Stat(cfg.Local.Path)
				require.NoError(t, err)
				assert.True(t, info.IsDir())
			},
		},
		{
			name: "Should fail to create local storage in a file path",
			cfgFunc: func(t *testing.T) Config {
				t.Helper()

				file := filepath.Join(t.TempDir(), "file")
				require.NoError(t, os.WriteFile(file, []byte("data"), 0o600))

				return Config{Provider: "local", Local: Local{Path: filepath.Join(file, "storage")}}
			},
			wantErrContain: "create storage directory",
		},
		{
			name: "Should fail to create local storage without path",
			cfgFunc: func(t *testing.T) Config {
				t.Helper()

				return Config{Provider: "local"}
			},
			wantErrContain: "storage path is empty",
		},
		{
			name: "Should create S3 storage",
			cfgFunc: func(t *testing.T) Config {
				t.Helper()

				return Config{Provider: "s3", S3: S3{
					Endpoint:       "http://localhost:9000",
					Region:         "us-east-1",
					Bucket:         "bucket",
					AccessKey:      "access",
					SecretKey:      "secret",
					ForcePathStyle: true,
					Prefix:         "/photos/",
				}}
			},
			check: func(t *testing.T, cfg Config) {
				t.Helper()

				s, err := New(t.Context(), cfg)
				require.NoError(t, err)

				s3s, ok := s.(*s3Storage)
				require.True(t, ok, "expected *s3Storage")
				assert.Equal(t, "photos", s3s.prefix)
			},
		},
		{
			name: "Should fail on unknown provider",
			cfgFunc: func(t *testing.T) Config {
				t.Helper()

				return Config{Provider: "ftp"}
			},
			wantErrContain: `unknown storage provider "ftp"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := tt.cfgFunc(t)

			_, err := New(t.Context(), cfg)
			if tt.wantErrContain != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErrContain)

				return
			}

			require.NoError(t, err)
			if tt.check != nil {
				tt.check(t, cfg)
			}
		})
	}
}

func TestNewS3Credentials(t *testing.T) {
	tests := []struct {
		name          string
		accessKey     string
		secretKey     string
		wantAccessKey string
		wantSecretKey string
	}{
		{
			name:          "Should use static credentials when access key is set",
			accessKey:     "static-access",
			secretKey:     "static-secret",
			wantAccessKey: "static-access",
			wantSecretKey: "static-secret",
		},
		{
			name:          "Should use AWS SDK chain when access key is empty",
			wantAccessKey: "env-access",
			wantSecretKey: "env-secret",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("AWS_ACCESS_KEY_ID", "env-access")
			t.Setenv("AWS_SECRET_ACCESS_KEY", "env-secret")
			t.Setenv("AWS_EC2_METADATA_DISABLED", "true")

			s, err := newS3(t.Context(), S3{
				Endpoint:  "http://localhost:9000",
				Region:    "us-east-1",
				Bucket:    "bucket",
				AccessKey: tt.accessKey,
				SecretKey: tt.secretKey,
			})
			require.NoError(t, err)

			creds, err := s.client.Options().Credentials.Retrieve(t.Context())
			require.NoError(t, err)
			assert.Equal(t, tt.wantAccessKey, creds.AccessKeyID)
			assert.Equal(t, tt.wantSecretKey, creds.SecretAccessKey)
		})
	}
}

type fakeAPIError struct {
	code string
}

func (e fakeAPIError) Error() string {
	return e.code
}

func (e fakeAPIError) ErrorCode() string {
	return e.code
}

type fakeStatusError struct {
	status int
}

func (e fakeStatusError) Error() string {
	return http.StatusText(e.status)
}

func (e fakeStatusError) HTTPStatusCode() int {
	return e.status
}

func TestMapGetObjectError(t *testing.T) {
	otherAPI := fakeAPIError{code: "InternalError"}
	otherStatus := fakeStatusError{status: http.StatusInternalServerError}
	other := errors.New("other error")

	tests := []struct {
		name string
		err  error
		want error
	}{
		{
			name: "Should map NoSuchKey API error",
			err:  fakeAPIError{code: "NoSuchKey"},
			want: ErrNotFound,
		},
		{
			name: "Should map NotFound API error",
			err:  fakeAPIError{code: "NotFound"},
			want: ErrNotFound,
		},
		{
			name: "Should map wrapped NoSuchKey API error",
			err:  fmt.Errorf("wrapped: %w", fakeAPIError{code: "NoSuchKey"}),
			want: ErrNotFound,
		},
		{
			name: "Should map 404 status error",
			err:  fakeStatusError{status: http.StatusNotFound},
			want: ErrNotFound,
		},
		{
			name: "Should keep other API error",
			err:  otherAPI,
			want: otherAPI,
		},
		{
			name: "Should keep other status error",
			err:  otherStatus,
			want: otherStatus,
		},
		{
			name: "Should keep unknown error",
			err:  other,
			want: other,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, mapGetObjectError(tt.err))
		})
	}
}

func TestS3Storage_Errors(t *testing.T) {
	const (
		bucket = "bucket"
		key    = "abc/hash.orig.png"
		body   = "image-bytes"
	)

	errorXML := `<?xml version="1.0" encoding="UTF-8"?>
<Error><Code>AccessDenied</Code><Message>denied</Message></Error>`

	newServer := func(t *testing.T, status int, responseBody string) *s3Storage {
		t.Helper()

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(responseBody))
		}))
		t.Cleanup(srv.Close)

		client := s3.NewFromConfig(aws.Config{
			Region:           "us-east-1",
			Credentials:      credentials.NewStaticCredentialsProvider("access", "secret", ""),
			RetryMaxAttempts: 1,
		}, func(o *s3.Options) {
			o.BaseEndpoint = aws.String(srv.URL)
			o.UsePathStyle = true
		})

		return &s3Storage{client: client, bucket: bucket, prefix: "photos"}
	}

	tests := []struct {
		name    string
		status  int
		body    string
		call    func(ctx context.Context, s *s3Storage) error
		wantErr string
	}{
		{
			name:   "Put forbidden",
			status: http.StatusForbidden,
			body:   errorXML,
			call: func(ctx context.Context, s *s3Storage) error {
				return s.Put(ctx, key, strings.NewReader(body), int64(len(body)), "image/png")
			},
			wantErr: "put s3 object",
		},
		{
			name:   "Put server error",
			status: http.StatusInternalServerError,
			body:   errorXML,
			call: func(ctx context.Context, s *s3Storage) error {
				return s.Put(ctx, key, strings.NewReader(body), int64(len(body)), "image/png")
			},
			wantErr: "put s3 object",
		},
		{
			name:   "Delete forbidden",
			status: http.StatusForbidden,
			body:   errorXML,
			call: func(ctx context.Context, s *s3Storage) error {
				return s.Delete(ctx, key)
			},
			wantErr: "delete s3 object",
		},
		{
			name:   "Delete server error",
			status: http.StatusInternalServerError,
			body:   errorXML,
			call: func(ctx context.Context, s *s3Storage) error {
				return s.Delete(ctx, key)
			},
			wantErr: "delete s3 object",
		},
		{
			name:   "Delete missing object is ignored",
			status: http.StatusNotFound,
			body: `<?xml version="1.0" encoding="UTF-8"?>
<Error><Code>NoSuchKey</Code><Message>The specified key does not exist.</Message></Error>`,
			call: func(ctx context.Context, s *s3Storage) error {
				return s.Delete(ctx, key)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newServer(t, tt.status, tt.body)
			err := tt.call(t.Context(), s)

			if tt.wantErr == "" {
				require.NoError(t, err)

				return
			}

			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}

func TestS3Storage_NetworkErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	endpoint := srv.URL
	srv.Close()

	client := s3.NewFromConfig(aws.Config{
		Region:           "us-east-1",
		Credentials:      credentials.NewStaticCredentialsProvider("access", "secret", ""),
		RetryMaxAttempts: 1,
	}, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(endpoint)
		o.UsePathStyle = true
	})
	s := &s3Storage{client: client, bucket: "bucket"}

	err := s.Put(t.Context(), "abc/hash.orig.png", strings.NewReader("data"), 4, "image/png")
	require.ErrorContains(t, err, "put s3 object")

	err = s.Delete(t.Context(), "abc/hash.orig.png")
	require.ErrorContains(t, err, "delete s3 object")
}

func TestS3ObjectKey(t *testing.T) {
	key := "abc/hash.orig.png"

	tests := []struct {
		name   string
		prefix string
		want   string
	}{
		{
			name:   "Should keep logical key without prefix",
			prefix: "",
			want:   key,
		},
		{
			name:   "Should add prefix only to physical key",
			prefix: "photos",
			want:   "photos/" + key,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &s3Storage{prefix: tt.prefix}

			assert.Equal(t, tt.want, s.objectKey(key))
		})
	}
}

func TestS3Storage(t *testing.T) {
	const (
		bucket   = "bucket"
		key      = "abc/hash.orig.png"
		payload  = "image-bytes"
		notFound = `<?xml version="1.0" encoding="UTF-8"?>
<Error><Code>NoSuchKey</Code><Message>The specified key does not exist.</Message></Error>`
	)

	var requests []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path)

		switch {
		case r.Method == http.MethodPut:
			_, _ = io.Copy(io.Discard, r.Body)
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, key):
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
			_, _ = w.Write([]byte(payload))
		case r.Method == http.MethodGet:
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(notFound))
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(srv.Close)

	client := s3.NewFromConfig(aws.Config{
		Region:      "us-east-1",
		Credentials: credentials.NewStaticCredentialsProvider("access", "secret", ""),
	}, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(srv.URL)
		o.UsePathStyle = true
	})

	s := &s3Storage{client: client, bucket: bucket, prefix: "photos"}
	ctx := t.Context()

	require.NoError(t, s.Put(ctx, key, strings.NewReader(payload), int64(len(payload)), "image/png"))

	r, size, err := s.Open(ctx, key)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, r.Close()) })

	got, err := io.ReadAll(r)
	require.NoError(t, err)
	assert.Equal(t, []byte(payload), got)
	assert.Equal(t, int64(len(payload)), size)

	_, _, err = s.Open(ctx, "abc/missing.orig.png")
	require.ErrorIs(t, err, ErrNotFound)

	require.NoError(t, s.Delete(ctx, key))

	assert.Equal(t, []string{
		"PUT /" + bucket + "/photos/" + key,
		"GET /" + bucket + "/photos/" + key,
		"GET /" + bucket + "/photos/abc/missing.orig.png",
		"DELETE /" + bucket + "/photos/" + key,
	}, requests)
}

func tempFiles(t *testing.T, root string) []string {
	t.Helper()

	var found []string

	require.NoError(t, filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if !entry.IsDir() && strings.HasPrefix(entry.Name(), ".tmp-") {
			found = append(found, path)
		}

		return nil
	}))

	return found
}

func FuzzLocalPath(f *testing.F) {
	f.Add("")
	f.Add("ok/key.png")
	f.Add("../escape.png")
	f.Add("a/../../escape.png")
	f.Add("/absolute.png")

	root := f.TempDir()

	f.Fuzz(func(t *testing.T, key string) {
		l := &local{root: root}

		path, err := l.path(key)
		if err != nil {
			require.ErrorIs(t, err, ErrInvalidKey)

			return
		}

		rel, err := filepath.Rel(root, path)
		require.NoError(t, err)
		assert.True(t, filepath.IsLocal(rel), "path %q escapes root %q", path, root)
	})
}

func FuzzBlobKey(f *testing.F) {
	f.Add("", "orig", "png")
	f.Add("ab", "orig", "png")
	f.Add("abc", "orig", "png")
	f.Add("fullhash", "full", "jpg")

	f.Fuzz(func(t *testing.T, hash, variant, ext string) {
		// Имя ключа собирается из непустых variant/ext; чисто точечные
		// комбинации дают "." или ".." без содержательного ключа.
		if strings.ContainsAny(hash+variant+ext, `/\`) || strings.Trim(hash+variant+ext, ".") == "" {
			return
		}

		key := blobKey(hash, variant, ext)

		assert.False(t, filepath.IsAbs(key), "absolute key %q", key)
		for part := range strings.SplitSeq(key, "/") {
			assert.NotEqual(t, "..", part, "path traversal in key %q", key)
		}
	})
}
