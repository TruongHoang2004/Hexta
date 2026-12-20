package repository

// statsRollupStatements rebuild the whole UTC hours [@from, @to) of the statistics rollup, in order, inside one
// transaction (StatsRepository.Rollup). The conversation tables are only read here. Each insert fills a disjoint set of
// stats_hourly columns, so a later group fills its own columns on the row an earlier group created, and the first two
// statements make the rebuild idempotent: whatever the window held is replaced by what the sources say now.
//
// Dimensions: the connection is the thread's (the nil UUID for a simulator thread); the bot is the bot agent that
// wrote, decided or handed over the item (the nil UUID otherwise, so customer and member messages and thread counts
// belong to no bot).
//
// Sessions (EPIC-013 R4): a handover closes one session and a person opens the next, so the session measures are
// restated. closed_conversations counts the sessions that ended a conversation (expired or closed by a person), not
// every session close; handoffs counts bot sessions closed by a handover to the team; the first reply time is per
// session, over the messages of its range (a message stored while the thread waited belongs to no session).
var statsRollupStatements = []string{
	`DELETE FROM stats_hourly WHERE bucket_hour >= @from AND bucket_hour < @to`,
	`DELETE FROM stats_active_customers WHERE bucket_hour >= @from AND bucket_hour < @to`,

	// Messages by creation hour. A draft is a reply waiting for review and was never sent, so it is not a message.
	// author_agent_id is set for a bot-written message only.
	`INSERT INTO stats_hourly (tenant_id, bucket_hour, connection_id, bot_agent_id, inbound_messages, outbound_messages, failed_messages)
SELECT m.tenant_id, date_trunc('hour', m.created_at, 'UTC'), COALESCE(t.connection_id, '` + statsNilID + `'::uuid), COALESCE(m.author_agent_id, '` + statsNilID + `'::uuid),
 count(*) FILTER (WHERE m.direction = 'inbound'),
 count(*) FILTER (WHERE m.direction = 'outbound'),
 count(*) FILTER (WHERE m.direction = 'outbound' AND m.delivery_status = 'failed')
FROM messaging_messages m
JOIN messaging_threads t ON t.tenant_id = m.tenant_id AND t.id = m.thread_id
WHERE m.created_at >= @from AND m.created_at < @to AND m.status <> 'draft'
GROUP BY 1, 2, 3, 4
ON CONFLICT (tenant_id, bucket_hour, connection_id, bot_agent_id) DO UPDATE SET
 inbound_messages = EXCLUDED.inbound_messages, outbound_messages = EXCLUDED.outbound_messages, failed_messages = EXCLUDED.failed_messages`,

	// New conversations: threads created in the hour.
	`INSERT INTO stats_hourly (tenant_id, bucket_hour, connection_id, bot_agent_id, new_conversations)
SELECT t.tenant_id, date_trunc('hour', t.created_at, 'UTC'), COALESCE(t.connection_id, '` + statsNilID + `'::uuid), '` + statsNilID + `'::uuid, count(*)
FROM messaging_threads t
WHERE t.created_at >= @from AND t.created_at < @to
GROUP BY 1, 2, 3, 4
ON CONFLICT (tenant_id, bucket_hour, connection_id, bot_agent_id) DO UPDATE SET new_conversations = EXCLUDED.new_conversations`,

	// Closed conversations: sessions that ended the conversation in the hour, expired or closed by a person. A session
	// closed by a handover, takeover, reassignment, release, return to the bot or reroute is not a closed conversation.
	`INSERT INTO stats_hourly (tenant_id, bucket_hour, connection_id, bot_agent_id, closed_conversations)
SELECT u.tenant_id, date_trunc('hour', u.closed_at, 'UTC'), COALESCE(t.connection_id, '` + statsNilID + `'::uuid), '` + statsNilID + `'::uuid, count(*)
FROM messaging_turns u
JOIN messaging_threads t ON t.tenant_id = u.tenant_id AND t.id = u.thread_id
WHERE u.closed_at >= @from AND u.closed_at < @to AND u.close_cause IN ('expired', 'closed_manually')
GROUP BY 1, 2, 3, 4
ON CONFLICT (tenant_id, bucket_hour, connection_id, bot_agent_id) DO UPDATE SET closed_conversations = EXCLUDED.closed_conversations`,

	// Handoffs: bot sessions the bot handed over to its team in the hour (close cause handed_off), for the thread's bot
	// agent.
	`INSERT INTO stats_hourly (tenant_id, bucket_hour, connection_id, bot_agent_id, handoffs)
SELECT u.tenant_id, date_trunc('hour', u.closed_at, 'UTC'), COALESCE(t.connection_id, '` + statsNilID + `'::uuid), t.agent_id, count(*)
FROM messaging_turns u
JOIN messaging_threads t ON t.tenant_id = u.tenant_id AND t.id = u.thread_id
WHERE u.closed_at >= @from AND u.closed_at < @to AND u.close_cause = 'handed_off' AND u.handler_kind = 'bot'
GROUP BY 1, 2, 3, 4
ON CONFLICT (tenant_id, bucket_hour, connection_id, bot_agent_id) DO UPDATE SET handoffs = EXCLUDED.handoffs`,

	// Reply proposals by creation hour: what the AI answered and what it cost. The status is the one the proposal has
	// now, so a draft that staff sent a day later counts as sent in the hour it was created once the lookback covers it.
	// ai_errors and ai_held list the reasons Go records (reply router, bot actions, playbook rules).
	`INSERT INTO stats_hourly (tenant_id, bucket_hour, connection_id, bot_agent_id, ai_sent, ai_auto_sent, ai_discarded, ai_errors, ai_held,
 ai_input_tokens, ai_output_tokens, ai_cached_input_tokens)
SELECT p.tenant_id, date_trunc('hour', p.created_at, 'UTC'), COALESCE(t.connection_id, '` + statsNilID + `'::uuid), COALESCE(p.bot_agent_id, '` + statsNilID + `'::uuid),
 count(*) FILTER (WHERE p.source = 'ai' AND p.status IN ('sent', 'auto_sent')),
 count(*) FILTER (WHERE p.source = 'ai' AND p.status = 'auto_sent'),
 count(*) FILTER (WHERE p.source = 'ai' AND p.status = 'discarded'),
 count(*) FILTER (WHERE p.reason IN ('ai_basis_mismatch', 'ai_failed', 'ai_run_conflict', 'ai_timeout', 'ai_unavailable', 'ai_unreachable')),
 count(*) FILTER (WHERE p.reason IN ('internal_id_in_text', 'playbook_review', 'playbook_rule')),
 COALESCE(sum(p.ai_input_tokens), 0), COALESCE(sum(p.ai_output_tokens), 0), COALESCE(sum(p.ai_cached_input_tokens), 0)
FROM messaging_reply_proposals p
JOIN messaging_threads t ON t.tenant_id = p.tenant_id AND t.id = p.thread_id
WHERE p.created_at >= @from AND p.created_at < @to
GROUP BY 1, 2, 3, 4
ON CONFLICT (tenant_id, bucket_hour, connection_id, bot_agent_id) DO UPDATE SET
 ai_sent = EXCLUDED.ai_sent, ai_auto_sent = EXCLUDED.ai_auto_sent, ai_discarded = EXCLUDED.ai_discarded,
 ai_errors = EXCLUDED.ai_errors, ai_held = EXCLUDED.ai_held, ai_input_tokens = EXCLUDED.ai_input_tokens,
 ai_output_tokens = EXCLUDED.ai_output_tokens, ai_cached_input_tokens = EXCLUDED.ai_cached_input_tokens`,

	// First reply time, per session by its range: for every session whose first reply fell in the window, the wait from
	// the first customer message of that session, attributed to the hour and to the author of that reply. A session
	// whose first reply came before any customer message of its range has no wait and is left out: the handler wrote
	// first, or (a member who took a waiting thread) the customer's messages arrived before the session opened.
	`INSERT INTO stats_hourly (tenant_id, bucket_hour, connection_id, bot_agent_id, first_response_ms_sum, first_response_count)
SELECT r.tenant_id, date_trunc('hour', fo.created_at, 'UTC'), COALESCE(t.connection_id, '` + statsNilID + `'::uuid), COALESCE(fo.author_agent_id, '` + statsNilID + `'::uuid),
 COALESCE(sum((extract(epoch FROM (fo.created_at - fin.first_in)) * 1000)::bigint), 0), count(*)
FROM (SELECT DISTINCT u.tenant_id, u.thread_id, u.first_seq, COALESCE(u.last_seq, 9223372036854775807) AS last_seq
      FROM messaging_messages m
      JOIN messaging_turns u ON u.tenant_id = m.tenant_id AND u.thread_id = m.thread_id
        AND m.thread_seq >= u.first_seq AND m.thread_seq <= COALESCE(u.last_seq, 9223372036854775807)
      WHERE m.direction = 'outbound' AND m.created_at >= @from AND m.created_at < @to) r
JOIN LATERAL (SELECT min(x.created_at) AS first_in FROM messaging_messages x
              WHERE x.tenant_id = r.tenant_id AND x.thread_id = r.thread_id AND x.thread_seq BETWEEN r.first_seq AND r.last_seq
                AND x.direction = 'inbound') fin ON true
JOIN LATERAL (SELECT x.created_at, x.author_agent_id FROM messaging_messages x
              WHERE x.tenant_id = r.tenant_id AND x.thread_id = r.thread_id AND x.thread_seq BETWEEN r.first_seq AND r.last_seq
                AND x.direction = 'outbound'
              ORDER BY x.thread_seq LIMIT 1) fo ON true
JOIN messaging_threads t ON t.tenant_id = r.tenant_id AND t.id = r.thread_id
WHERE fo.created_at >= @from AND fo.created_at < @to AND fin.first_in IS NOT NULL AND fin.first_in <= fo.created_at
GROUP BY 1, 2, 3, 4
ON CONFLICT (tenant_id, bucket_hour, connection_id, bot_agent_id) DO UPDATE SET
 first_response_ms_sum = EXCLUDED.first_response_ms_sum, first_response_count = EXCLUDED.first_response_count`,

	// Active customers: threads that wrote at least once in the hour, so any range counts them exactly.
	`INSERT INTO stats_active_customers (tenant_id, bucket_hour, thread_id, connection_id)
SELECT m.tenant_id, date_trunc('hour', m.created_at, 'UTC'), m.thread_id, COALESCE(t.connection_id, '` + statsNilID + `'::uuid)
FROM messaging_messages m
JOIN messaging_threads t ON t.tenant_id = m.tenant_id AND t.id = m.thread_id
WHERE m.direction = 'inbound' AND m.created_at >= @from AND m.created_at < @to
GROUP BY 1, 2, 3, 4`,
}
