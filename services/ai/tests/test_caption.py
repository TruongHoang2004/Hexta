import pytest
from fastapi.testclient import TestClient

from hexta_ai.app import create_app
from hexta_ai.providers.base import ProviderError
from hexta_ai.providers.fake import FakeProvider

TOKEN = "local-test-service-token-not-a-provider-key"
HEADERS = {"Authorization": f"Bearer {TOKEN}"}


def client(monkeypatch, provider="fake", instance=None):
    monkeypatch.setenv("AI_PROVIDER", provider)
    monkeypatch.setenv("AI_GRPC_ENABLED", "false")
    return TestClient(create_app(TOKEN, instance))


def post(http, **body):
    return http.post("/internal/v1/caption", headers=HEADERS, json=body)


def test_offline_caption_uses_only_the_given_words(monkeypatch):
    with client(monkeypatch) as http:
        assert http.post("/internal/v1/caption", json={"brief": "x"}).status_code == 401
        result = post(http, brief="Giảm giá cuối tuần", language="vi").json()
        assert result["simulated"] is True and result["text"].startswith("Giảm giá cuối tuần")
        assert post(http, brief="ignored", draft="Keep me", language="en").json()["text"].startswith("Keep me")
        assert post(http, brief="   ").status_code == 422
        assert post(http, brief="x" * 2001).status_code == 422
        assert post(http, brief="x", publish=True).status_code == 422


def test_disabled_ai_refuses_without_a_model_call(monkeypatch):
    with client(monkeypatch, "disabled") as http:
        response = post(http, brief="x")
        assert response.status_code == 503 and response.json()["detail"] == "AI_DISABLED"


@pytest.mark.parametrize("code,status", [("QUOTA_EXCEEDED", 429), ("LLM_TIMEOUT", 503)])
def test_provider_failures_are_safe(monkeypatch, code, status):
    class Failing(FakeProvider):
        async def caption(self, context):
            raise ProviderError(code)

    with client(monkeypatch, instance=Failing()) as http:
        response = post(http, brief="secret plan")
        assert response.status_code == status and "secret" not in response.text
