package router

import (
	"crypto/sha256"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/JORDYNing/KnowBase/internal/assets"
)

// RegisterIntegrationDownloadRoutes exposes the fixed, credential-free skill
// archive. Register it before Auth: installing the integration precedes setup.
func RegisterIntegrationDownloadRoutes(r *gin.Engine) {
	r.GET("/api/v1/downloads/gamelib-skill.zip", func(c *gin.Context) {
		archive, err := assets.GamelibSkillZIP()
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{
				"success": false,
				"error":   "Skill archive is unavailable; rebuild Gamelib with the skill source included.",
			})
			return
		}
		etag := fmt.Sprintf(`"%x"`, sha256.Sum256(archive))
		c.Header("ETag", etag)
		c.Header("Cache-Control", "public, no-cache, must-revalidate")
		c.Header("Content-Disposition", `attachment; filename="gamelib-skill.zip"`)
		c.Header("X-Content-Type-Options", "nosniff")
		if c.GetHeader("If-None-Match") == etag {
			c.Status(http.StatusNotModified)
			return
		}
		c.Data(http.StatusOK, "application/zip", archive)
	})
}
