package http

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	wfv1 "github.com/argoproj/argo-workflows/v4/pkg/apis/workflow/v1alpha1"
	"github.com/argoproj/argo-workflows/v4/util/logging"
)

// TestSaveRequestFraming pins how Save frames the PUT of a file: the method,
// the body the server receives, and whether the length is declared or the
// body is sent chunked. The length is always declared, 0 for an empty file,
// because pre-signed S3 PUT URLs refuse chunked uploads.
func TestSaveRequestFraming(t *testing.T) {
	tests := []struct {
		name             string
		content          string
		contentLength    int64
		transferEncoding []string
	}{
		{"NonEmpty", "temporary file's content", 24, nil},
		{"Empty", "", 0, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tempFile := filepath.Join(t.TempDir(), "tmpfile")
			require.NoError(t, os.WriteFile(tempFile, []byte(tt.content), 0o600))
			var method string
			var body []byte
			var contentLength int64
			var transferEncoding []string
			svr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				method = r.Method
				contentLength = r.ContentLength
				transferEncoding = r.TransferEncoding
				var err error
				body, err = io.ReadAll(r.Body)
				assert.NoError(t, err)
				w.WriteHeader(http.StatusCreated)
			}))
			defer svr.Close()
			driver := ArtifactDriver{Client: &http.Client{}}
			art := wfv1.Artifact{ArtifactLocation: wfv1.ArtifactLocation{HTTP: &wfv1.HTTPArtifact{URL: svr.URL}}}
			require.NoError(t, driver.Save(logging.TestContext(t.Context()), tempFile, &art))
			assert.Equal(t, http.MethodPut, method)
			assert.Equal(t, tt.content, string(body))
			assert.Equal(t, tt.contentLength, contentLength)
			assert.Equal(t, tt.transferEncoding, transferEncoding)
		})
	}
}
