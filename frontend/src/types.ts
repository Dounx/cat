export interface Schema {
  type?: string
  title?: string
  description?: string
  format?: string
  enum?: string[]
  // what to show for each enum value, in the same order
  'x-enum-titles'?: string[]
  'x-enum-notes'?: string[]
  // offer values to pick from: a conversation or senders seen in recent
  // events, or the options the plugin itself lists for this field
  'x-pick'?: 'conversation' | 'actor' | 'option'
  // several values, one per line, chosen from a list that can be searched:
  // the one given here, or with "x-pick": "option" the one the plugin lists
  'x-multi'?: boolean
  default?: unknown
  required?: string[]
  'x-order'?: string[]
  properties?: Record<string, Schema>
}
export interface ActionSpec {
  name: string
  title: string
  description?: string
  params?: Schema
}
export interface Plugin {
  id: string
  name: string
  version: string
  description?: string
  icon?: string
  category: 'channel' | 'monitor' | 'processor'
  capabilities: string[]
  config_schema?: Schema
  actions?: ActionSpec[]
  events?: { type: string; title: string }[]
  // what a rule's trigger node can ask of an instance: which feeds to watch, say
  trigger_params?: Schema
  singleton?: boolean
  // works without being set up: comes with an instance of its own
  default_instance?: boolean
  ingress?: boolean
  setup?: boolean
  builtin: boolean
}
export interface Instance {
  id: string
  plugin: string
  name: string
  enabled: boolean
  config: Record<string, unknown>
  status: string
  error?: string
}
export interface HubEvent {
  id: string
  source: string
  plugin: string
  type: string
  time: string
  conversation?: { id: string; kind?: string; name?: string }
  actor?: { id: string; name?: string; is_bot?: boolean }
  payload: Record<string, unknown>
  raw?: unknown
}
export interface Step {
  id: string
  instance: string
  action: string
  params?: Record<string, unknown>
  continue_on_error?: boolean
  timeout_seconds?: number
  // how many more times a failed action is tried, and how long to wait
  // before the first of them (the wait doubles after that)
  retries?: number
  retry_wait_seconds?: number
  // stream incremental text output to the triggering chat channel in place
  stream_reply?: boolean
}
// A rule drawn as a graph: trigger, condition and action nodes wired together.
// A trigger node names the events that start there, and with `params` asks
// its sources for something of its own (a feed to watch) and takes only the
// events emitted for that. An edge leaving a
// condition with branch "else" is taken when the condition does not hold; one
// whose `from` is "trigger" starts at the rule's own sources and types, in a
// graph saved without trigger nodes. A condition with `instance` set is put to
// that instance (a model) instead of being worked out from `condition`, and
// one with `choices` comes to one of them instead of yes or no: an edge
// leaving it names its choice as the branch.
export interface GraphNode extends Step {
  kind: 'trigger' | 'condition' | 'action'
  condition?: string
  choices?: string[]
  sources?: string[]
  types?: string[]
  meta?: Record<string, any>
}
export interface GraphEdge {
  from: string
  to: string
  branch?: string
}
export interface TokenUsage {
  prompt: number
  completion: number
  total: number
}
export interface RuleStats {
  rule_id: string
  runs_24h: number
  ok_24h: number
  failed_24h: number
  running: number
  last_run_at?: string
  last_status?: string
  tokens_24h: TokenUsage
  total_runs: number
  total_tokens: number
}
export interface Rule {
  id: string
  name: string
  enabled: boolean
  sources?: string[]
  types?: string[]
  condition?: string
  steps: Step[]
  graph?: { nodes: GraphNode[]; edges: GraphEdge[] }
  meta?: Record<string, any>
  error?: string
  stats?: RuleStats
}
export interface StepResult {
  id: string
  instance: string
  action: string
  params?: Record<string, unknown>
  output?: Record<string, unknown>
  error?: string
  duration_ms: number
  // how many times the action was tried, when more than once
  attempts?: number
  // the step kept the run from going on, without having failed: what
  // follows runs later, as a run of its own (a batch being gathered)
  held?: boolean
  // simulated without invoking the target instance
  dry_run?: boolean
  // the step is still in flight and streaming partial output
  running?: boolean
}
// One node a run came to: by which wire, and for a condition which way it
// left (`branch`: none when it held, "else", or the choice picked) and what
// it came to.
export interface Visit {
  node: string
  from?: string
  via?: string
  branch?: string
  value?: unknown
  error?: string
}
export interface Run {
  id: string
  rule_id: string
  rule_name: string
  event_id: string
  status: string
  started_at: string
  finished_at?: string
  steps: StepResult[]
  replay?: boolean
  // simulated trial run with no side effects
  dry_run?: boolean
  // the step this run went on from, when an earlier run was held there
  resumed?: string
  // the path the event took through the rule's graph, node by node
  trace?: Visit[]
  // the rule as it stood for this run; comes only with a run asked for by id
  rule?: Rule
}

export type UpdateChannel = 'latest' | 'stable'

// What the hub knows of its own version and of a newer one.
export interface Update {
  version: string
  // off: this build does not update. ready: latest is downloaded, and
  // installing it restarts the hub. manual: latest has to be installed by hand.
  state: 'off' | 'current' | 'downloading' | 'ready' | 'manual' | 'failed' | 'restarting'
  channel?: UpdateChannel
  channel_locked?: boolean
  latest?: string
  notes?: string
  reason?: string
  done?: number
  total?: number
  checked_at?: string
}

export interface LogEntry {
  instance: string
  level: string
  message: string
  time: string
}

export interface ApprovalRequest {
  id: string
  rule_id: string
  rule_name?: string
  step_id: string
  event_id: string
  run_id?: string
  title: string
  detail?: string
  status: 'pending' | 'approved' | 'rejected' | 'expired'
  comment?: string
  on_timeout?: 'reject' | 'approve'
  resume_on_reject?: boolean
  created_at: string
  expires_at?: string
  decided_at?: string
}

export interface BackupInstance {
  id: string
  plugin: string
  name: string
  enabled: boolean
  config: Record<string, unknown>
  masked_secrets?: string[]
}

export interface WorkspaceBackup {
  format: string
  version: number
  exported_at: string
  settings: {
    public_url?: string
    market_url?: string
  }
  instances: BackupInstance[]
  rules: Rule[]
}

export interface BackupImportResult {
  instances_imported: number
  instances_skipped: number
  rules_imported: number
  rules_skipped: number
  settings_updated: boolean
  warnings: string[]
  needs_secrets: string[]
}
