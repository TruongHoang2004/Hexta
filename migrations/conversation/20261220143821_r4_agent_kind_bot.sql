-- EPIC-013 R4 (W1): a bot agent's kind is named bot (was ai; design section 5). Data only: the previous migration
-- lets the kind check accept both names, the next one accepts bot and team only. Agent ids do not change.
UPDATE "agents" SET "kind" = 'bot' WHERE "kind" = 'ai';
