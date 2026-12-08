package dto

import "time"

type StartFacebookOAuthRequest struct {
	RedirectURI string `json:"redirect_uri" validate:"required,url,max=2048"`
}
type StartFacebookOAuthResponse struct {
	AuthURL   string    `json:"auth_url"`
	ExpiresAt time.Time `json:"expires_at"`
}
type FacebookOAuthCallbackQuery struct {
	Code  string `form:"code" validate:"omitempty,max=2048"`
	State string `form:"state" validate:"required,max=128"`
	Error string `form:"error" validate:"omitempty,max=256"`
}
type SelectableFacebookPageDTO struct {
	PageID       string `json:"page_id"`
	PageName     string `json:"page_name"`
	Availability string `json:"availability"`
}
type FacebookOAuthPagesResponse struct {
	TenantID       string                      `json:"tenant_id"`
	OAuthSessionID string                      `json:"oauth_session_id"`
	ExpiresAt      time.Time                   `json:"expires_at"`
	Pages          []SelectableFacebookPageDTO `json:"pages"`
}
type ConnectFacebookPagesRequest struct {
	OAuthSessionID string   `json:"oauth_session_id" validate:"required,uuid"`
	PageIDs        []string `json:"page_ids" validate:"required,min=1,max=20,unique,dive,required,max=64"`
}

// ConnectionDTO is one channel connection of any type. AccountUsername is set for platforms with handles (Telegram
// @bot_username). Actions lists what an owner may do next in the current state.
type ConnectionDTO struct {
	ID               string    `json:"id"`
	TenantID         string    `json:"tenant_id"`
	Platform         string    `json:"platform" enums:"facebook,telegram,testplatform"`
	AccountID        string    `json:"account_id"`
	AccountName      string    `json:"account_name"`
	AccountUsername  string    `json:"account_username,omitempty"`
	Version          int64     `json:"version"`
	Status           string    `json:"status" enums:"active,paused,auth_expired"`
	Actions          []string  `json:"actions"`
	LastErrorCode    string    `json:"last_error_code,omitempty"`
	LastErrorMessage string    `json:"last_error_message,omitempty"`
	UpdatedAt        time.Time `json:"updated_at"`
	// Publishing is posting access, absent when the type cannot publish or publishing is off.
	Publishing string `json:"publishing,omitempty" enums:"active,not_granted"`
}
type ListConnectionsQuery struct {
	Platform string `form:"platform" validate:"omitempty,oneof=facebook telegram testplatform"`
}
type ListConnectionsResponse struct {
	Connections []ConnectionDTO `json:"connections"`
}
type ConnectFacebookPagesResponse struct {
	Connections []ConnectionDTO `json:"connections"`
}

// UpdateConnectionRequest: rotate_token requires the type's new credential, bot_token (Telegram) or base_url (test
// platform), and both are rejected otherwise; rotate_token is accepted only for connection types that rotate
// credentials.
type UpdateConnectionRequest struct {
	Action   string `json:"action" validate:"required,oneof=pause resume disconnect rotate_token"`
	BotToken string `json:"bot_token,omitempty" validate:"required_if=Action rotate_token BaseURL '',max=128"`
	BaseURL  string `json:"base_url,omitempty" validate:"omitempty,max=512,excluded_with=BotToken"`
}

// Credential is the new credential of a rotate_token, whichever field carries it.
func (r UpdateConnectionRequest) Credential() string {
	if r.BaseURL != "" {
		return r.BaseURL
	}
	return r.BotToken
}

// ConnectTestPlatformRequest carries the test platform URL (for example a Cloudflare quick tunnel to the local mock
// platform). The connector generates the bot token; the API never stores or logs the URL.
type ConnectTestPlatformRequest struct {
	BaseURL string `json:"base_url" validate:"required,max=512"`
}

// ConnectTelegramBotRequest carries a raw Bot Token. It is forwarded to the connector and never logged, stored or
// returned by the API.
type ConnectTelegramBotRequest struct {
	BotToken string `json:"bot_token" validate:"required,max=128"`
}

// ChannelType describes one channel type Hexta can connect (channel routing plan C). Clients render connect flows,
// names and icons from it instead of knowing platforms.
type ChannelType struct {
	Type              string `json:"type"`
	DisplayName       string `json:"display_name"`
	Icon              string `json:"icon"`
	ThreadName        string `json:"thread_name"`
	Connect           string `json:"connect" enums:"oauth,credential,url"`
	CredentialLabel   string `json:"credential_label,omitempty"`
	RotatesCredential bool   `json:"rotates_credential"`
	// AttachmentLimits caps a staff attachment's size in bytes by media kind (absent kind: no channel limit).
	AttachmentLimits map[string]int64 `json:"attachment_limits"`
}

// ChannelTypesResponse lists the channel types ordered by type.
type ChannelTypesResponse struct {
	Items []ChannelType `json:"items"`
}
