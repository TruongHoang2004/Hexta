package service

import (
	"context"
	stderrors "errors"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// testPlatformMaxURL bounds a test platform URL, as the connector does.
const testPlatformMaxURL = 512

// testPlatformEnabled hides the test-only type entirely when the server has not enabled it.
func (s *ChannelService) testPlatformEnabled(ctx context.Context) *apperrors.Error {
	if !s.settings.TestPlatformEnabled {
		return apperrors.ErrNotFound(ctx, "channel type", "is not available")
	}
	if s.connector == nil {
		return apperrors.ErrSystemError(ctx, "test platform channel is not configured").SetHTTPStatus(http.StatusServiceUnavailable)
	}
	return nil
}

// testPlatformURL checks the shape of a test platform URL: https, or http to a loopback host for local development,
// with no user info, path, query or fragment. The connector is the authority on which addresses it will call.
func testPlatformURL(ctx context.Context, raw string) (string, *apperrors.Error) {
	raw = strings.TrimSpace(raw)
	invalid := apperrors.ErrBadRequest(ctx).SetDetail("base_url must be the https:// address of the test platform, such as https://<name>.trycloudflare.com")
	u, err := url.Parse(raw)
	if raw == "" || len(raw) > testPlatformMaxURL || err != nil || u.Opaque != "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || u.Hostname() == "" {
		return "", invalid
	}
	host := strings.ToLower(u.Hostname())
	loopback := host == "localhost" || strings.HasSuffix(host, ".localhost")
	if ip, err := netip.ParseAddr(host); err == nil && ip.Unmap().IsLoopback() {
		loopback = true
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && loopback) {
		return "", invalid
	}
	return raw, nil
}

// verifyTestPlatform authorizes the owner, then has the connector generate (or keep, with botID) a bot on the platform
// at baseURL and check it with getMe. The owner check comes first so a non-owner can never make the connector call a
// URL. The URL is passed through and never stored or logged by the API.
func (s *ChannelService) verifyTestPlatform(ctx context.Context, tenant, actor, baseURL, botID string) (*types.TestPlatformBot, *apperrors.Error) {
	if err := s.authorized(ctx, tenant, actor, true, func(repository.ChannelStore) *apperrors.Error { return nil }); err != nil {
		return nil, err
	}
	call, cancel := context.WithTimeout(ctx, channelConnectorWait)
	bot, err := s.connector.VerifyTestPlatform(call, baseURL, botID)
	cancel()
	switch {
	case stderrors.Is(err, types.ErrConnectorCredential):
		return nil, apperrors.ErrBadRequest(ctx).SetDetail(types.ChannelPlatforms[types.ChannelPlatformTestPlatform].CredentialRejectedMessage)
	case stderrors.Is(err, types.ErrConnectorProvider):
		return nil, apperrors.ErrSystemError(ctx, "the test platform did not answer; check that the mock platform and its tunnel are running").SetHTTPStatus(http.StatusBadGateway)
	case err != nil:
		return nil, connectorError(ctx, types.ChannelPlatformTestPlatform, err)
	case botID != "" && bot.ID != botID:
		return nil, apperrors.ErrConflict(ctx, "test platform", "answered for a different bot")
	}
	if bot.DisplayName == "" {
		bot.DisplayName = types.ChannelPlatforms[types.ChannelPlatformTestPlatform].DisplayName
	}
	return bot, nil
}

// ConnectTestPlatform connects a new test platform bot by URL: the connector generates the bot token, verifies it with
// getMe and registers the webhook. Only the bot identity is stored here.
func (s *ChannelService) ConnectTestPlatform(ctx context.Context, tenant, actor, rawURL string) (*types.ChannelConnection, *apperrors.Error) {
	if err := s.testPlatformEnabled(ctx); err != nil {
		return nil, err
	}
	baseURL, err := testPlatformURL(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	bot, err := s.verifyTestPlatform(ctx, tenant, actor, baseURL, "")
	if err != nil {
		return nil, err
	}
	now := s.now()
	var result types.ChannelConnection
	err = s.authorized(ctx, tenant, actor, true, func(r repository.ChannelStore) *apperrors.Error {
		existing, err := r.TenantAccount(ctx, tenant, types.ChannelPlatformTestPlatform, bot.ID)
		if err != nil {
			return err
		}
		if existing == nil || existing.Status == types.ChannelStatusDisconnected {
			result = types.ChannelConnection{ID: uuid.NewString(), TenantID: tenant, Platform: types.ChannelPlatformTestPlatform, AccountID: bot.ID, AccountName: bot.DisplayName, AccountUsername: bot.Username, Status: types.ChannelStatusActive, Version: 1, Enabled: true, UpdatedAt: now}
			if err := r.InsertConnection(ctx, result); err != nil {
				return err
			}
		} else {
			result = *existing
			result.Version++
			result.AccountName, result.AccountUsername, result.Status, result.Enabled, result.LastErrorCode, result.LastErrorMessage, result.UpdatedAt = bot.DisplayName, bot.Username, types.ChannelStatusActive, true, "", "", now
			if err := r.SaveConnection(ctx, result, existing.Version); err != nil {
				return err
			}
		}
		return r.Audit(ctx, tenant, actor, "channel.testplatform.connect", "messaging_connection", result.ID, map[string]any{"bot_id": bot.ID, "version": result.Version})
	})
	if err != nil {
		return nil, err
	}
	if err := s.sync(ctx, result, types.ConnectorConnection{OAuthSessionID: bot.SessionID}); err != nil {
		return nil, err
	}
	return &result, nil
}

// UpdateTestPlatformConnection applies pause/resume/disconnect, or rotate_token, which moves the bot to a new URL (a
// restarted tunnel) and re-activates the connection. Pause and disconnect stay possible when the type is disabled.
func (s *ChannelService) UpdateTestPlatformConnection(ctx context.Context, tenant, actor, id, action, rawURL string) (*types.ChannelConnection, *apperrors.Error) {
	if action != types.ChannelActionRotateToken {
		if strings.TrimSpace(rawURL) != "" {
			return nil, apperrors.ErrBadRequest(ctx).SetDetail("base_url is only accepted with rotate_token")
		}
		if action == types.ChannelActionResume {
			if err := s.testPlatformEnabled(ctx); err != nil {
				return nil, err
			}
		}
		return s.updateConnection(ctx, types.ChannelPlatformTestPlatform, tenant, actor, id, action)
	}
	if err := s.testPlatformEnabled(ctx); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(id); err != nil {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("invalid connection ID")
	}
	baseURL, err := testPlatformURL(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	var current *types.ChannelConnection
	err = s.authorized(ctx, tenant, actor, true, func(r repository.ChannelStore) *apperrors.Error {
		var err *apperrors.Error
		current, err = r.Connection(ctx, tenant, id, false)
		return err
	})
	if err != nil {
		return nil, err
	}
	if current.Platform != types.ChannelPlatformTestPlatform {
		return nil, apperrors.ErrNotFound(ctx, "connection", "not found")
	}
	if current.Status == types.ChannelStatusDisconnected {
		return nil, apperrors.ErrConflict(ctx, "connection", "is disconnected; connect the test platform again")
	}
	bot, err := s.verifyTestPlatform(ctx, tenant, actor, baseURL, current.AccountID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	var result types.ChannelConnection
	err = s.authorized(ctx, tenant, actor, true, func(r repository.ChannelStore) *apperrors.Error {
		c, err := r.Connection(ctx, tenant, id, true)
		if err != nil {
			return err
		}
		if c.Platform != types.ChannelPlatformTestPlatform || c.AccountID != bot.ID {
			return apperrors.ErrNotFound(ctx, "connection", "not found")
		}
		if c.Status == types.ChannelStatusDisconnected {
			return apperrors.ErrConflict(ctx, "connection", "is disconnected; connect the test platform again")
		}
		result = *c
		result.Version++
		result.AccountName, result.AccountUsername, result.Status, result.Enabled, result.LastErrorCode, result.LastErrorMessage, result.UpdatedAt = bot.DisplayName, bot.Username, types.ChannelStatusActive, true, "", "", now
		if err := r.SaveConnection(ctx, result, c.Version); err != nil {
			return err
		}
		return r.Audit(ctx, tenant, actor, "channel.testplatform.rotate_token", "messaging_connection", id, map[string]any{"version": result.Version, "status": result.Status})
	})
	if err != nil {
		return nil, err
	}
	if err := s.sync(ctx, result, types.ConnectorConnection{OAuthSessionID: bot.SessionID}); err != nil {
		return nil, err
	}
	return &result, nil
}
