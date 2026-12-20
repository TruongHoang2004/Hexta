package bootstrap

import (
	"context"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/connector/internal/repository"
)

type recorded struct{ keys []string }

func (r *recorded) Publish(_ context.Context, key string, _ []byte) error {
	r.keys = append(r.keys, key)
	return nil
}

func TestRelayKeepsRowsItCannotPublish(t *testing.T) {
	publishers := map[string]topicPublisher{}
	sent := map[string]*recorded{}
	for _, topic := range resultTopics {
		sent[topic] = &recorded{}
		publishers[topic] = sent[topic]
	}
	ctx := context.Background()
	for _, topic := range resultTopics {
		if err := publishOutbound(ctx, publishers, repository.LeasedOutbound{Topic: topic, Key: "k"}); err != nil || len(sent[topic].keys) != 1 {
			t.Fatal("publish", topic, err)
		}
	}
	if err := publishOutbound(ctx, publishers, repository.LeasedOutbound{Topic: "hexta.future.result.v1"}); err == nil {
		t.Fatal("an unknown topic must stay unsent")
	}
	for _, topic := range []string{retiredHealthTopic, retiredPublishResultTopic} {
		if err := publishOutbound(ctx, publishers, repository.LeasedOutbound{Topic: topic}); err != nil {
			t.Fatal("a retired topic is finished without publishing", topic, err)
		}
	}
}
