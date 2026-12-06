.PHONY: test e2e tidy

# Mock platform unit tests (no environment needed).
test:
	go test -count=1 ./mockplatform/...

# End-to-end scenarios against a deployed environment, by URL only (see README.md):
#   HEXTA_API_URL=https://... HEXTA_WEB_URL=https://... HEXTA_MOCK_URL=https://... make e2e
e2e:
	HEXTA_E2E=1 go test -count=1 -v ./e2e/...

tidy:
	go mod tidy
