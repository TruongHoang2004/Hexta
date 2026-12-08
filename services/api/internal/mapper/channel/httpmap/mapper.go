// Package httpmap converts channel use-case values to HTTP DTOs. Credentials never exist in these values.
package httpmap

import (
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/dto"
)

func Connection(value types.ChannelConnection) dto.ConnectionDTO {
	return dto.ConnectionDTO{ID: value.ID, TenantID: value.TenantID, Platform: value.Platform, AccountID: value.AccountID, AccountName: value.AccountName, AccountUsername: value.AccountUsername, Version: value.Version, Status: value.Status, Actions: types.ChannelConnectionActions(value), LastErrorCode: value.LastErrorCode, LastErrorMessage: value.LastErrorMessage, UpdatedAt: value.UpdatedAt, Publishing: value.Publishing}
}
func Connections(values []types.ChannelConnection) []dto.ConnectionDTO {
	result := make([]dto.ConnectionDTO, len(values))
	for i, v := range values {
		result[i] = Connection(v)
	}
	return result
}
func OAuthStart(value types.ChannelOAuthStart) dto.StartFacebookOAuthResponse {
	return dto.StartFacebookOAuthResponse{AuthURL: value.AuthURL, ExpiresAt: value.ExpiresAt}
}
func OAuthPages(value types.ChannelOAuthPages) dto.FacebookOAuthPagesResponse {
	result := dto.FacebookOAuthPagesResponse{TenantID: value.TenantID, OAuthSessionID: value.OAuthSessionID, ExpiresAt: value.ExpiresAt, Pages: make([]dto.SelectableFacebookPageDTO, len(value.Pages))}
	for i, p := range value.Pages {
		result.Pages[i] = dto.SelectableFacebookPageDTO{PageID: p.PageID, PageName: p.PageName, Availability: p.Availability}
	}
	return result
}

// ChannelTypes maps the channel type registry; it holds no credentials.
func ChannelTypes(values []types.ChannelType) dto.ChannelTypesResponse {
	result := dto.ChannelTypesResponse{Items: make([]dto.ChannelType, len(values))}
	for i, v := range values {
		limits := map[string]int64{}
		for kind, limit := range v.AttachmentLimits {
			limits[kind] = limit
		}
		result.Items[i] = dto.ChannelType{Type: v.Type, DisplayName: v.DisplayName, Icon: v.Icon, ThreadName: v.ThreadName, Connect: v.Connect,
			CredentialLabel: v.CredentialLabel, RotatesCredential: v.RotatesCredential, AttachmentLimits: limits}
	}
	return result
}
