# Legacy connector secret files

Since 2026-12-01 the connector secrets are `.env` values (`CONNECTOR_CREDENTIAL_KEY`, `META_APP_SECRET`,
`META_VERIFY_TOKEN`). Servers set up earlier keep them here as uid-10001 files: move the values to `.env` before the
first release with this change deploys (the deploy agent cannot read these files), and keep the files with the same
values until no rollback target is older than that release, because older releases still mount them. See "Move
connector secrets to `.env`" in `infrastructure/README.deploy.md`. The files in this directory are git-ignored.
