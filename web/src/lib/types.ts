// Client API object shapes (Pterodactyl transformers).

export interface Allocation {
  id: number
  ip: string
  ip_alias: string | null
  port: number
  notes: string | null
  is_default: boolean
}

export interface Variable {
  name: string
  description: string
  env_variable: string
  default_value: string
  server_value: string | null
  is_editable: boolean
  rules: string
}

export interface Server {
  server_owner: boolean
  identifier: string
  internal_id: number
  uuid: string
  name: string
  node: string
  is_node_under_maintenance: boolean
  sftp_details: { ip: string; port: number }
  description: string
  limits: { memory: number; swap: number; disk: number; io: number; cpu: number; threads: string | null; oom_disabled: boolean }
  invocation: string
  docker_image: string
  egg_features: string[] | null
  feature_limits: { databases: number | null; allocations: number | null; backups: number | null }
  status: string | null
  is_suspended: boolean
  is_installing: boolean
  is_transferring: boolean
  relationships?: {
    allocations?: { data: { attributes: Allocation }[] }
    variables?: { data: { attributes: Variable }[] }
  }
}

export interface Resources {
  current_state: string
  is_suspended: boolean
  resources: {
    memory_bytes: number
    cpu_absolute: number
    disk_bytes: number
    network_rx_bytes: number
    network_tx_bytes: number
    uptime: number
  }
}

export interface ActivityLog {
  id: string
  batch: string | null
  event: string
  is_api: boolean
  ip: string | null
  description: string | null
  properties: Record<string, unknown>
  has_additional_metadata: boolean
  timestamp: string
  relationships?: { actor?: { attributes: { username: string; email: string; image: string } } | null }
}
