// Package httpmap converts quick replies to HTTP DTOs.
package httpmap

import (
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/dto"
)

func QuickReply(value types.QuickReply) dto.QuickReply {
	return dto.QuickReply{ID: value.ID, Title: value.Title, Body: value.Body, Version: value.Version, CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt}
}

// QuickReplies maps the list; an empty list is an empty JSON array, never null.
func QuickReplies(values []types.QuickReply) dto.QuickRepliesResponse {
	result := dto.QuickRepliesResponse{Items: make([]dto.QuickReply, len(values))}
	for i, value := range values {
		result.Items[i] = QuickReply(value)
	}
	return result
}
