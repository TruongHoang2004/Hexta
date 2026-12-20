-- EPIC-013 R4 (plan section 4, W1): empty the session summary cache. Its key (session_id) is a conversation session
-- (turn) id, and R4 deletes every session in the API database (migrations/api/20261220143651_r4_conversation_reset),
-- so no row can be read again. The table is a cache: deleting rows is always safe, and this is a no-op when it is empty.
TRUNCATE TABLE ai_runtime.session_summaries;
