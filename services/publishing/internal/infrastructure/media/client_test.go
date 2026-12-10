package media

import (
	"context"
	"errors"
	"testing"
	"time"

	mediav1 "github.com/TruongHoang2004/Hexta/packages/shared/gen/go/media/v1"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/core/types"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestNewClientValidatesConfiguration(t *testing.T) {
	unconfigured, err := NewClient("", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = unconfigured.Media(context.Background(), "t", []string{"x"}, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatal("unconfigured read", err)
	}
	if err = unconfigured.Delete(context.Background(), "t", []string{"x"}); !errors.Is(err, ErrUnavailable) {
		t.Fatal("unconfigured delete", err)
	}
	for _, c := range []struct{ addr, token string }{{"media:50052", "short"}, {"http://media:50052", "0123456789abcdef01234567"}} {
		if _, err := NewClient(c.addr, c.token); err == nil {
			t.Error("invalid configuration accepted", c.addr)
		}
	}
	client, err := NewClient("media:50052", "0123456789abcdef01234567")
	if err != nil {
		t.Fatal(err)
	}
	_ = client.Close()
}

func TestViewKeepsURLsOnlyForReadyObjects(t *testing.T) {
	expires := time.Now().Add(time.Minute).UTC()
	ready := view(&mediav1.Media{Id: "a", Status: mediav1.Status_STATUS_READY, Urls: map[string]string{"thumb": "u"}, UrlsExpireAt: timestamppb.New(expires), Width: 3})
	if ready.Status != types.MediaReady || ready.URLs["thumb"] != "u" || ready.URLsExpireAt == nil || !ready.URLsExpireAt.Equal(expires) || ready.Width != 3 {
		t.Fatal("ready", ready)
	}
	pending := view(&mediav1.Media{Id: "b", Status: mediav1.Status_STATUS_PROCESSING, Urls: map[string]string{"thumb": "u"}})
	if pending.Status != types.MediaProcessing || pending.URLs != nil {
		t.Fatal("processing objects carry no URL", pending)
	}
	if unknown := view(&mediav1.Media{Status: mediav1.Status_STATUS_UNSPECIFIED}); unknown.Status != types.MediaUnavailable {
		t.Fatal("unknown status", unknown)
	}
}

func TestMapErrorKeepsActionableOutcomes(t *testing.T) {
	cases := map[codes.Code]error{codes.ResourceExhausted: types.ErrMediaTooLarge, codes.NotFound: types.ErrMediaNotFound, codes.FailedPrecondition: types.ErrMediaPrecondition, codes.InvalidArgument: types.ErrMediaPrecondition, codes.Unavailable: types.ErrMediaUnavailable, codes.Internal: types.ErrMediaUnavailable}
	for code, want := range cases {
		if got := mapError(status.Error(code, "detail")); !errors.Is(got, want) {
			t.Error(code, got)
		}
	}
	if protoKind("video") != mediav1.Kind_KIND_VIDEO || protoKind("avatar") != mediav1.Kind_KIND_UNSPECIFIED {
		t.Fatal("kind mapping")
	}
}
