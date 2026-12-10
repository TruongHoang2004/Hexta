package types

import (
	"time"
	"unicode/utf8"
)

const (
	LibraryMaxTitle = 255
	LibraryMaxList  = 200
)

// LibraryItem is reusable post content. ChannelID is a preference, empty for any channel.
type LibraryItem struct {
	ID, TenantID, ChannelID, Title, Content, LinkURL, MediaKind, CreatedBy string
	MediaIDs                                                               []string
	Reel                                                                   bool
	PublishCount                                                           int
	LastPublishedAt, ArchivedAt                                            *time.Time
	Version                                                                int64
	CreatedAt, UpdatedAt                                                   time.Time
}

// LibraryInput is the editable part of an item.
type LibraryInput struct {
	ChannelID, Title, Content, LinkURL string
	MediaIDs                           []string
	Reel                               bool
}

// Valid applies the same content rules as a post.
func (i LibraryInput) Valid() bool {
	return utf8.ValidString(i.Title) && utf8.RuneCountInString(i.Title) <= LibraryMaxTitle && ValidPostContent(i.Content, i.LinkURL, i.MediaIDs)
}

// LibraryVisible: an item with a preferred channel follows that channel; one without is for anyone with a channel.
func LibraryVisible(item LibraryItem, access map[string]ChannelAccess) bool {
	if item.ChannelID == "" {
		return len(access) > 0
	}
	_, ok := access[item.ChannelID]
	return ok
}

// LibraryAuthor reports whether the person may write items for the channel, or for any channel when empty.
func LibraryAuthor(channelID string, access map[string]ChannelAccess) bool {
	if channelID != "" {
		return access[channelID].CanCreate()
	}
	for _, a := range access {
		if a.CanCreate() {
			return true
		}
	}
	return false
}
