export interface Schema {
  type?: string
  title?: string
  description?: string
  format?: string
  enum?: string[]
  'x-enum-titles'?: string[]
  'x-enum-notes'?: string[]
  'x-pick'?: 'conversation' | 'actor' | 'option'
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
  trigger_params?: Schema
  singleton?: boolean
  default_instance?: boolean
  ingress?: boolean
  ingress_when?: string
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
export type IdentityKind = 'conversation' | 'actor'

export interface IdentityLabel {
  source: string
  kind: IdentityKind
  id: string
  name: string
  updated_at?: string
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
  retries?: number
  retry_wait_seconds?: number
  stream_reply?: boolean
}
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
  attempts?: number
  held?: boolean
  dry_run?: boolean
  running?: boolean
}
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
  dry_run?: boolean
  resumed?: string
  trace?: Visit[]
  rule?: Rule
}

export interface TrialOutcome {
  run: Run | null
  error?: string
  event_id?: string
  event?: Partial<HubEvent>
}

export type UpdateChannel = 'latest' | 'stable'

export interface Update {
  version: string
  state: 'off' | 'current' | 'downloading' | 'ready' | 'manual' | 'failed' | 'restarting'
  checking?: boolean
  channel?: UpdateChannel
  channel_locked?: boolean
  auto_check?: boolean
  auto_restart?: boolean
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
  labels?: IdentityLabel[]
}

export interface BackupImportResult {
  instances_imported: number
  instances_skipped: number
  rules_imported: number
  rules_skipped: number
  labels_imported?: number
  settings_updated: boolean
  warnings: string[]
  needs_secrets: string[]
}
