package service

import (
	"context"
	"net/http"
	"strings"
	"unicode/utf8"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/repository"
)

// CaptionWriter suggests post text.
type CaptionWriter interface {
	Caption(context.Context, types.CaptionRequest) (types.Caption, error)
}

// WithCaptions enables AI suggestions.
func (s *PublishingPostService) WithCaptions(writer CaptionWriter) *PublishingPostService {
	s.captions = writer
	return s
}

// Caption suggests text for someone who may write posts. Nothing is saved and nothing is published: the person
// decides whether to use it. The AI call is made outside any transaction.
func (s *PublishingPostService) Caption(ctx context.Context, tenant, actor string, input types.CaptionRequest) (types.Caption, *apperrors.Error) {
	input.Brief, input.Draft, input.Tone = strings.TrimSpace(input.Brief), strings.TrimSpace(input.Draft), strings.TrimSpace(input.Tone)
	fits := func(text string, limit int) bool {
		return utf8.ValidString(text) && utf8.RuneCountInString(text) <= limit
	}
	if (input.Brief == "" && input.Draft == "") || !fits(input.Brief, types.CaptionMaxBrief) || !fits(input.Draft, types.CaptionMaxDraft) || !fits(input.Tone, types.CaptionMaxTone) {
		return types.Caption{}, apperrors.ErrBadRequest(ctx).SetDetail("say what the post is about (at most 2000 characters) or give a draft (at most 4000)")
	}
	if input.Language != "en" {
		input.Language = "vi"
	}
	if err := s.within(ctx, tenant, actor, func(_ repository.PublishingPostStore, access map[string]types.ChannelAccess) *apperrors.Error {
		if !canAuthor(access) {
			return apperrors.ErrForbidden(ctx).SetDetail("you cannot post to any channel")
		}
		return nil
	}); err != nil {
		return types.Caption{}, err
	}
	unavailable := apperrors.ErrSystemError(ctx, "AI suggestions are unavailable").SetHTTPStatus(http.StatusServiceUnavailable)
	if s.captions == nil {
		return types.Caption{}, unavailable
	}
	result, err := s.captions.Caption(ctx, input)
	if err != nil {
		return types.Caption{}, unavailable
	}
	if utf8.RuneCountInString(result.Text) > types.CaptionMaxDraft {
		return types.Caption{}, unavailable
	}
	return result, nil
}
