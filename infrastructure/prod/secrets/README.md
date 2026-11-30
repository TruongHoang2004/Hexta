# Legacy connector secret files

Since 2026-12-01 the connector secrets are `.env` values (`CONNECTOR_CREDENTIAL_KEY`, `META_APP_SECRET`,
`META_VERIFY_TOKEN`); new servers leave this directory empty. Servers set up earlier may still keep them here as
files, which `scripts/prod.sh` reads when `.env` lacks the value. See "Configuration and secrets" in
`infrastructure/README.deploy.md` for moving them to `.env`. The files in this directory are git-ignored.
