/** Period presets; day ranges are computed in the browser's local time zone. */
export type StatsPeriod = "today" | "7d" | "30d" | "custom";

export interface StatsFilter {
  period: StatsPeriod;
  /** Local calendar days (YYYY-MM-DD), both inclusive; used only with the "custom" period. */
  from: string;
  to: string;
  /** "" means every channel connection. */
  connectionID: string;
  /** "" means every bot. */
  botID: string;
}

/** Every measure of one interval or bucket; the shape of the API's `current`, `previous` and series points. */
export interface StatsTotals {
  inbound_messages: number;
  outbound_messages: number;
  failed_messages: number;
  new_conversations: number;
  /** Sessions that ended the conversation (expired or closed by a person); handovers are not counted. */
  closed_conversations: number;
  active_customers: number;
  /** Bot sessions handed over to the agent's team. */
  handoffs: number;
  ai_sent: number;
  /** Subset of ai_sent: sent without staff review. */
  ai_auto_sent: number;
  ai_discarded: number;
  ai_errors: number;
  /** Approximation: AI answers a guardrail kept for staff review. */
  ai_held: number;
  /**
   * Mean time from a session's first customer message to its first reply, over `first_response_count` sessions; 0 when
   * none was measured.
   */
  first_response_avg_ms: number;
  first_response_count: number;
  ai_input_tokens: number;
  ai_output_tokens: number;
  /** Subset of ai_input_tokens served from the provider's prompt cache. */
  ai_cached_input_tokens: number;
}

export interface StatsPoint extends StatsTotals {
  /** Start of the hour or local day, RFC3339. */
  bucket: string;
}

export type StatsGranularity = "hour" | "day";

export interface Statistics {
  filters: {
    from: string;
    to: string;
    connection_id: string | null;
    bot_id: string | null;
    granularity: StatsGranularity;
    timezone: string;
  };
  current: StatsTotals;
  /** The interval of equal length right before the requested one. */
  previous: StatsTotals;
  series: StatsPoint[];
  /** Live count now, not part of the rollup. */
  open_conversations: number;
  /** Narrowed to one bot: customer messages, conversation counts and customers belong to no bot and read 0. */
  bot_scoped: boolean;
  /** How far the rollup has reached; null before its first run. */
  computed_through: string | null;
}

/** A pickable filter value: a channel connection or a bot. */
export interface StatsOption {
  id: string;
  label: string;
}
