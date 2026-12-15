package management

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/clienterror"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/util"
	sdkAuth "github.com/router-for-me/CLIProxyAPI/v8/sdk/auth"
	log "github.com/sirupsen/logrus"
)

// ImportKiroAPIKey validates a Kiro API key by listing its models and saves it as an auth record.
func (h *Handler) ImportKiroAPIKey(c *gin.Context) {
	if h == nil || h.cfg == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "config unavailable"})
		return
	}
	if h.cfg.AuthDir == "" {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "auth directory not configured"})
		return
	}

	var body struct {
		APIKey     string `json:"api_key"`
		Email      string `json:"email"`
		ProfileArn string `json:"profile_arn"`
	}
	raw, err := io.ReadAll(c.Request.Body)
	if err != nil {
		c.JSON(clienterror.HTTPStatusFromErrorOr(err, http.StatusBadRequest), gin.H{"error": "invalid request body"})
		return
	}
	if len(bytes.TrimSpace(raw)) > 0 {
		if errUnmarshal := json.Unmarshal(raw, &body); errUnmarshal != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid json", "message": errUnmarshal.Error()})
			return
		}
	}
	apiKey := strings.TrimSpace(body.APIKey)
	email := strings.TrimSpace(body.Email)
	profileArn := strings.TrimSpace(body.ProfileArn)
	if apiKey == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "api_key required"})
		return
	}
	if profileArn != "" && !strings.HasPrefix(profileArn, "arn:aws:") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid profile_arn", "message": "profile_arn must start with arn:aws:"})
		return
	}

	ctx := context.Background()
	if reqCtx := c.Request.Context(); reqCtx != nil {
		ctx = reqCtx
	}
	// A timeout is allowed here because this request only acquires the credential.
	client := util.SetProxy(&h.cfg.SDKConfig, &http.Client{Timeout: 30 * time.Second})
	record, err := sdkAuth.NewKiroAPIKeyAuth(ctx, client, apiKey, email, profileArn)
	if err != nil {
		log.WithField("email", email).Warnf("kiro api key check failed: %v", err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "kiro_key_check_failed", "message": err.Error()})
		return
	}
	savedPath, err := h.saveTokenRecord(ctx, record)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "save_failed", "message": err.Error()})
		return
	}
	models, _ := record.Metadata["models"].([]any)
	c.JSON(http.StatusOK, gin.H{
		"status":    "ok",
		"auth-file": savedPath,
		"email":     email,
		"models":    len(models),
	})
}
