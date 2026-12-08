package router

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/JORDYNing/KnowBase/internal/assets"
)

func TestIntegrationSkillDownloadPublicInStandardAndLite(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, lite := range []bool{false, true} {
		name := "standard"
		if lite {
			name = "lite"
		}
		t.Run(name, func(t *testing.T) {
			r := gin.New()
			if lite {
				webDir := t.TempDir()
				require.NoError(t, os.WriteFile(filepath.Join(webDir, "index.html"), []byte("frontend spa"), 0o600))
				t.Setenv("GAMELIB_WEB_DIR", webDir)
				serveFrontendStatic(r)
			}
			RegisterIntegrationDownloadRoutes(r)
			r.Use(func(c *gin.Context) { c.AbortWithStatus(http.StatusUnauthorized) })
			r.GET("/api/v1/private", func(c *gin.Context) { c.Status(http.StatusOK) })
			recorder := httptest.NewRecorder()
			r.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/downloads/gamelib-skill.zip", nil))
			require.Equal(t, http.StatusOK, recorder.Code)
			require.Equal(t, "application/zip", recorder.Header().Get("Content-Type"))
			require.Equal(t, `attachment; filename="gamelib-skill.zip"`, recorder.Header().Get("Content-Disposition"))
			require.Equal(t, "nosniff", recorder.Header().Get("X-Content-Type-Options"))
			require.Equal(t, "public, no-cache, must-revalidate", recorder.Header().Get("Cache-Control"))
			archive, err := assets.GamelibSkillZIP()
			require.NoError(t, err)
			require.Equal(t, archive, recorder.Body.Bytes())
			require.NotEmpty(t, recorder.Header().Get("ETag"))
			cached := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, "/api/v1/downloads/gamelib-skill.zip", nil)
			request.Header.Set("If-None-Match", recorder.Header().Get("ETag"))
			r.ServeHTTP(cached, request)
			require.Equal(t, http.StatusNotModified, cached.Code)
			require.Empty(t, cached.Body.Bytes())
			private := httptest.NewRecorder()
			r.ServeHTTP(private, httptest.NewRequest(http.MethodGet, "/api/v1/private", nil))
			require.Equal(t, http.StatusUnauthorized, private.Code)
		})
	}
}

func TestIntegrationDownloadDoesNotAcceptFilePaths(t *testing.T) {
	r := gin.New()
	RegisterIntegrationDownloadRoutes(r)
	for _, path := range []string{"/api/v1/downloads/private.env", "/api/v1/downloads/gamelib/secret", "/api/v1/downloads/other.zip"} {
		recorder := httptest.NewRecorder()
		r.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusNotFound, recorder.Code)
	}
}
