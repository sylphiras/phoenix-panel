package models

import "time"

// User is a row of `users`. Password is a bcrypt hash ($2y$) as written by
// Laravel. TotpSecret is encrypted with APP_KEY.
type User struct {
	ID                  uint32     `db:"id" json:"id"`
	ExternalID          *string    `db:"external_id" json:"external_id"`
	UUID                string     `db:"uuid" json:"uuid"`
	Username            string     `db:"username" json:"username"`
	Email               string     `db:"email" json:"email"`
	NameFirst           *string    `db:"name_first" json:"first_name"`
	NameLast            *string    `db:"name_last" json:"last_name"`
	Password            string     `db:"password" json:"-"`
	RememberToken       *string    `db:"remember_token" json:"-"`
	Language            string     `db:"language" json:"language"`
	RootAdmin           bool       `db:"root_admin" json:"root_admin"`
	UseTotp             bool       `db:"use_totp" json:"2fa"`
	TotpSecret          *string    `db:"totp_secret" json:"-"`
	TotpAuthenticatedAt *time.Time `db:"totp_authenticated_at" json:"-"`
	Gravatar            bool       `db:"gravatar" json:"gravatar"`
	CreatedAt           *time.Time `db:"created_at" json:"created_at"`
	UpdatedAt           *time.Time `db:"updated_at" json:"updated_at"`
}

// UserSSHKey is a row of `user_ssh_keys` (soft deleted).
type UserSSHKey struct {
	ID          uint32     `db:"id" json:"id"`
	UserID      uint32     `db:"user_id" json:"user_id"`
	Name        string     `db:"name" json:"name"`
	Fingerprint string     `db:"fingerprint" json:"fingerprint"`
	PublicKey   string     `db:"public_key" json:"public_key"`
	CreatedAt   *time.Time `db:"created_at" json:"created_at"`
	UpdatedAt   *time.Time `db:"updated_at" json:"updated_at"`
	DeletedAt   *time.Time `db:"deleted_at" json:"-"`
}

// RecoveryToken is a row of `recovery_tokens` (hashed 2FA recovery codes).
type RecoveryToken struct {
	ID        uint64     `db:"id" json:"id"`
	UserID    uint32     `db:"user_id" json:"user_id"`
	Token     string     `db:"token" json:"-"`
	CreatedAt *time.Time `db:"created_at" json:"created_at"`
}

// API key types stored in api_keys.key_type.
const (
	APIKeyTypeNone        uint8 = 0
	APIKeyTypeAccount     uint8 = 1 // Client API
	APIKeyTypeApplication uint8 = 2 // Application API
	APIKeyTypeDaemonUser  uint8 = 3
	APIKeyTypeDaemonApp   uint8 = 4
)

// Application API permission levels stored in the r_* columns of api_keys.
const (
	APIPermissionNone  uint8 = 0
	APIPermissionRead  uint8 = 1
	APIPermissionWrite uint8 = 2
	APIPermissionRW    uint8 = 3
)

// APIKey is a row of `api_keys`. Token is encrypted with APP_KEY; the full
// key a client sends is Identifier + decrypted token.
type APIKey struct {
	ID               uint32     `db:"id" json:"id"`
	UserID           uint32     `db:"user_id" json:"user_id"`
	KeyType          uint8      `db:"key_type" json:"key_type"`
	Identifier       *string    `db:"identifier" json:"identifier"`
	Token            string     `db:"token" json:"-"`
	AllowedIPs       *string    `db:"allowed_ips" json:"allowed_ips"` // JSON array as text
	Memo             *string    `db:"memo" json:"description"`
	LastUsedAt       *time.Time `db:"last_used_at" json:"last_used_at"`
	ExpiresAt        *time.Time `db:"expires_at" json:"expires_at"`
	CreatedAt        *time.Time `db:"created_at" json:"created_at"`
	UpdatedAt        *time.Time `db:"updated_at" json:"updated_at"`
	RServers         uint8      `db:"r_servers" json:"r_servers"`
	RNodes           uint8      `db:"r_nodes" json:"r_nodes"`
	RAllocations     uint8      `db:"r_allocations" json:"r_allocations"`
	RUsers           uint8      `db:"r_users" json:"r_users"`
	RLocations       uint8      `db:"r_locations" json:"r_locations"`
	RNests           uint8      `db:"r_nests" json:"r_nests"`
	REggs            uint8      `db:"r_eggs" json:"r_eggs"`
	RDatabaseHosts   uint8      `db:"r_database_hosts" json:"r_database_hosts"`
	RServerDatabases uint8      `db:"r_server_databases" json:"r_server_databases"`
}

// Location is a row of `locations`.
type Location struct {
	ID        uint32     `db:"id" json:"id"`
	Short     string     `db:"short" json:"short"`
	Long      *string    `db:"long" json:"long"`
	CreatedAt *time.Time `db:"created_at" json:"created_at"`
	UpdatedAt *time.Time `db:"updated_at" json:"updated_at"`
}

// Node is a row of `nodes`, one Wings daemon. DaemonToken is encrypted with
// APP_KEY. The camelCase daemon columns are kept as Pterodactyl named them.
type Node struct {
	ID                 uint32     `db:"id" json:"id"`
	UUID               string     `db:"uuid" json:"uuid"`
	Public             bool       `db:"public" json:"public"`
	Name               string     `db:"name" json:"name"`
	Description        *string    `db:"description" json:"description"`
	LocationID         uint32     `db:"location_id" json:"location_id"`
	FQDN               string     `db:"fqdn" json:"fqdn"`
	Scheme             string     `db:"scheme" json:"scheme"`
	BehindProxy        bool       `db:"behind_proxy" json:"behind_proxy"`
	MaintenanceMode    bool       `db:"maintenance_mode" json:"maintenance_mode"`
	Memory             uint32     `db:"memory" json:"memory"`
	MemoryOverallocate int32      `db:"memory_overallocate" json:"memory_overallocate"`
	Disk               uint32     `db:"disk" json:"disk"`
	DiskOverallocate   int32      `db:"disk_overallocate" json:"disk_overallocate"`
	UploadSize         uint32     `db:"upload_size" json:"upload_size"`
	DaemonTokenID      string     `db:"daemon_token_id" json:"-"`
	DaemonToken        string     `db:"daemon_token" json:"-"`
	DaemonListen       uint16     `db:"daemonListen" json:"daemon_listen"`
	DaemonSFTP         uint16     `db:"daemonSFTP" json:"daemon_sftp"`
	DaemonBase         string     `db:"daemonBase" json:"daemon_base"`
	CreatedAt          *time.Time `db:"created_at" json:"created_at"`
	UpdatedAt          *time.Time `db:"updated_at" json:"updated_at"`
}

// Allocation is a row of `allocations`, an IP and port on a node.
type Allocation struct {
	ID        uint32     `db:"id" json:"id"`
	NodeID    uint32     `db:"node_id" json:"node_id"`
	IP        string     `db:"ip" json:"ip"`
	IPAlias   *string    `db:"ip_alias" json:"alias"`
	Port      uint32     `db:"port" json:"port"`
	ServerID  *uint32    `db:"server_id" json:"server_id"`
	Notes     *string    `db:"notes" json:"notes"`
	CreatedAt *time.Time `db:"created_at" json:"created_at"`
	UpdatedAt *time.Time `db:"updated_at" json:"updated_at"`
}

// Nest is a row of `nests`, a group of eggs.
type Nest struct {
	ID          uint32     `db:"id" json:"id"`
	UUID        string     `db:"uuid" json:"uuid"`
	Author      string     `db:"author" json:"author"`
	Name        string     `db:"name" json:"name"`
	Description *string    `db:"description" json:"description"`
	CreatedAt   *time.Time `db:"created_at" json:"created_at"`
	UpdatedAt   *time.Time `db:"updated_at" json:"updated_at"`
}

// Egg is a row of `eggs`. ConfigFiles, ConfigStartup and ConfigLogs hold
// JSON as text, exactly as imported from an egg file.
type Egg struct {
	ID                 uint32     `db:"id" json:"id"`
	UUID               string     `db:"uuid" json:"uuid"`
	NestID             uint32     `db:"nest_id" json:"nest"`
	Author             string     `db:"author" json:"author"`
	Name               string     `db:"name" json:"name"`
	Description        *string    `db:"description" json:"description"`
	Features           JSON       `db:"features" json:"features"`
	DockerImages       JSON       `db:"docker_images" json:"docker_images"`
	FileDenylist       JSON       `db:"file_denylist" json:"file_denylist"`
	UpdateURL          *string    `db:"update_url" json:"update_url"`
	ConfigFiles        *string    `db:"config_files" json:"config_files"`
	ConfigStartup      *string    `db:"config_startup" json:"config_startup"`
	ConfigLogs         *string    `db:"config_logs" json:"config_logs"`
	ConfigStop         *string    `db:"config_stop" json:"config_stop"`
	ConfigFrom         *uint32    `db:"config_from" json:"config_from"`
	Startup            *string    `db:"startup" json:"startup"`
	ScriptContainer    string     `db:"script_container" json:"script_container"`
	CopyScriptFrom     *uint32    `db:"copy_script_from" json:"copy_script_from"`
	ScriptEntry        string     `db:"script_entry" json:"script_entry"`
	ScriptIsPrivileged bool       `db:"script_is_privileged" json:"script_is_privileged"`
	ScriptInstall      *string    `db:"script_install" json:"script_install"`
	CreatedAt          *time.Time `db:"created_at" json:"created_at"`
	UpdatedAt          *time.Time `db:"updated_at" json:"updated_at"`
	ForceOutgoingIP    bool       `db:"force_outgoing_ip" json:"force_outgoing_ip"`
}

// EggVariable is a row of `egg_variables`.
type EggVariable struct {
	ID           uint32     `db:"id" json:"id"`
	EggID        uint32     `db:"egg_id" json:"egg_id"`
	Name         string     `db:"name" json:"name"`
	Description  string     `db:"description" json:"description"`
	EnvVariable  string     `db:"env_variable" json:"env_variable"`
	DefaultValue string     `db:"default_value" json:"default_value"`
	UserViewable bool       `db:"user_viewable" json:"user_viewable"`
	UserEditable bool       `db:"user_editable" json:"user_editable"`
	Rules        *string    `db:"rules" json:"rules"`
	CreatedAt    *time.Time `db:"created_at" json:"created_at"`
	UpdatedAt    *time.Time `db:"updated_at" json:"updated_at"`
}

// Server statuses stored in servers.status. NULL means installed and normal.
const (
	ServerStatusInstalling      = "installing"
	ServerStatusInstallFailed   = "install_failed"
	ServerStatusReinstallFail   = "reinstall_failed"
	ServerStatusSuspended       = "suspended"
	ServerStatusRestoringBackup = "restoring_backup"
)

// Server is a row of `servers`.
type Server struct {
	ID              uint32     `db:"id" json:"id"`
	ExternalID      *string    `db:"external_id" json:"external_id"`
	UUID            string     `db:"uuid" json:"uuid"`
	UUIDShort       string     `db:"uuidShort" json:"identifier"`
	NodeID          uint32     `db:"node_id" json:"node"`
	Name            string     `db:"name" json:"name"`
	Description     string     `db:"description" json:"description"`
	Status          *string    `db:"status" json:"status"`
	SkipScripts     bool       `db:"skip_scripts" json:"skip_scripts"`
	OwnerID         uint32     `db:"owner_id" json:"user"`
	Memory          uint32     `db:"memory" json:"memory"`
	Swap            int32      `db:"swap" json:"swap"`
	Disk            uint32     `db:"disk" json:"disk"`
	IO              uint32     `db:"io" json:"io"`
	CPU             uint32     `db:"cpu" json:"cpu"`
	Threads         *string    `db:"threads" json:"threads"`
	OOMDisabled     bool       `db:"oom_disabled" json:"oom_disabled"`
	AllocationID    uint32     `db:"allocation_id" json:"allocation"`
	NestID          uint32     `db:"nest_id" json:"nest"`
	EggID           uint32     `db:"egg_id" json:"egg"`
	Startup         string     `db:"startup" json:"startup"`
	Image           string     `db:"image" json:"image"`
	AllocationLimit *uint32    `db:"allocation_limit" json:"allocation_limit"`
	DatabaseLimit   *uint32    `db:"database_limit" json:"database_limit"`
	BackupLimit     uint32     `db:"backup_limit" json:"backup_limit"`
	CreatedAt       *time.Time `db:"created_at" json:"created_at"`
	UpdatedAt       *time.Time `db:"updated_at" json:"updated_at"`
	InstalledAt     *time.Time `db:"installed_at" json:"installed_at"`
}

// ServerVariable is a row of `server_variables`.
type ServerVariable struct {
	ID            uint32     `db:"id" json:"id"`
	ServerID      *uint32    `db:"server_id" json:"server_id"`
	VariableID    uint32     `db:"variable_id" json:"variable_id"`
	VariableValue string     `db:"variable_value" json:"variable_value"`
	CreatedAt     *time.Time `db:"created_at" json:"created_at"`
	UpdatedAt     *time.Time `db:"updated_at" json:"updated_at"`
}

// Subuser is a row of `subusers`. Permissions is a JSON array of strings
// such as "control.console".
type Subuser struct {
	ID          uint32     `db:"id" json:"id"`
	UserID      uint32     `db:"user_id" json:"user_id"`
	ServerID    uint32     `db:"server_id" json:"server_id"`
	Permissions JSON       `db:"permissions" json:"permissions"`
	CreatedAt   *time.Time `db:"created_at" json:"created_at"`
	UpdatedAt   *time.Time `db:"updated_at" json:"updated_at"`
}

// DatabaseHost is a row of `database_hosts`. Password is encrypted.
type DatabaseHost struct {
	ID           uint32     `db:"id" json:"id"`
	Name         string     `db:"name" json:"name"`
	Host         string     `db:"host" json:"host"`
	Port         uint32     `db:"port" json:"port"`
	Username     string     `db:"username" json:"username"`
	Password     string     `db:"password" json:"-"`
	MaxDatabases *uint32    `db:"max_databases" json:"max_databases"`
	NodeID       *uint32    `db:"node_id" json:"node"`
	CreatedAt    *time.Time `db:"created_at" json:"created_at"`
	UpdatedAt    *time.Time `db:"updated_at" json:"updated_at"`
}

// Database is a row of `databases`, a database created for a server.
// Password is encrypted.
type Database struct {
	ID             uint32     `db:"id" json:"id"`
	ServerID       uint32     `db:"server_id" json:"server"`
	DatabaseHostID uint32     `db:"database_host_id" json:"host"`
	Database       string     `db:"database" json:"database"`
	Username       string     `db:"username" json:"username"`
	Remote         string     `db:"remote" json:"remote"`
	Password       string     `db:"password" json:"-"`
	MaxConnections *int32     `db:"max_connections" json:"max_connections"`
	CreatedAt      *time.Time `db:"created_at" json:"created_at"`
	UpdatedAt      *time.Time `db:"updated_at" json:"updated_at"`
}

// Backup is a row of `backups` (soft deleted).
type Backup struct {
	ID           uint64     `db:"id" json:"id"`
	ServerID     uint32     `db:"server_id" json:"server_id"`
	UUID         string     `db:"uuid" json:"uuid"`
	UploadID     *string    `db:"upload_id" json:"-"`
	IsSuccessful bool       `db:"is_successful" json:"is_successful"`
	IsLocked     bool       `db:"is_locked" json:"is_locked"`
	Name         string     `db:"name" json:"name"`
	IgnoredFiles string     `db:"ignored_files" json:"ignored_files"` // JSON array as text
	Disk         string     `db:"disk" json:"disk"`
	Checksum     *string    `db:"checksum" json:"checksum"`
	Bytes        uint64     `db:"bytes" json:"bytes"`
	CompletedAt  *time.Time `db:"completed_at" json:"completed_at"`
	CreatedAt    *time.Time `db:"created_at" json:"created_at"`
	UpdatedAt    *time.Time `db:"updated_at" json:"updated_at"`
	DeletedAt    *time.Time `db:"deleted_at" json:"-"`
}

// Schedule is a row of `schedules`.
type Schedule struct {
	ID             uint32     `db:"id" json:"id"`
	ServerID       uint32     `db:"server_id" json:"server_id"`
	Name           string     `db:"name" json:"name"`
	CronDayOfWeek  string     `db:"cron_day_of_week" json:"cron_day_of_week"`
	CronMonth      string     `db:"cron_month" json:"cron_month"`
	CronDayOfMonth string     `db:"cron_day_of_month" json:"cron_day_of_month"`
	CronHour       string     `db:"cron_hour" json:"cron_hour"`
	CronMinute     string     `db:"cron_minute" json:"cron_minute"`
	IsActive       bool       `db:"is_active" json:"is_active"`
	IsProcessing   bool       `db:"is_processing" json:"is_processing"`
	OnlyWhenOnline bool       `db:"only_when_online" json:"only_when_online"`
	LastRunAt      *time.Time `db:"last_run_at" json:"last_run_at"`
	NextRunAt      *time.Time `db:"next_run_at" json:"next_run_at"`
	CreatedAt      *time.Time `db:"created_at" json:"created_at"`
	UpdatedAt      *time.Time `db:"updated_at" json:"updated_at"`
}

// Task is a row of `tasks`, one step of a schedule.
type Task struct {
	ID                uint32     `db:"id" json:"id"`
	ScheduleID        uint32     `db:"schedule_id" json:"schedule_id"`
	SequenceID        uint32     `db:"sequence_id" json:"sequence_id"`
	Action            string     `db:"action" json:"action"`
	Payload           string     `db:"payload" json:"payload"`
	TimeOffset        uint32     `db:"time_offset" json:"time_offset"`
	IsQueued          bool       `db:"is_queued" json:"is_queued"`
	ContinueOnFailure bool       `db:"continue_on_failure" json:"continue_on_failure"`
	CreatedAt         *time.Time `db:"created_at" json:"created_at"`
	UpdatedAt         *time.Time `db:"updated_at" json:"updated_at"`
}

// Mount is a row of `mounts`. Linked to eggs, nodes and servers through the
// egg_mount, mount_node and mount_server pivot tables.
type Mount struct {
	ID            uint32  `db:"id" json:"id"`
	UUID          string  `db:"uuid" json:"uuid"`
	Name          string  `db:"name" json:"name"`
	Description   *string `db:"description" json:"description"`
	Source        string  `db:"source" json:"source"`
	Target        string  `db:"target" json:"target"`
	ReadOnly      bool    `db:"read_only" json:"read_only"`
	UserMountable bool    `db:"user_mountable" json:"user_mountable"`
}

// ServerTransfer is a row of `server_transfers`.
type ServerTransfer struct {
	ID                       uint32     `db:"id" json:"id"`
	ServerID                 uint32     `db:"server_id" json:"server_id"`
	Successful               *bool      `db:"successful" json:"successful"`
	OldNode                  uint32     `db:"old_node" json:"old_node"`
	NewNode                  uint32     `db:"new_node" json:"new_node"`
	OldAllocation            uint32     `db:"old_allocation" json:"old_allocation"`
	NewAllocation            uint32     `db:"new_allocation" json:"new_allocation"`
	OldAdditionalAllocations JSON       `db:"old_additional_allocations" json:"old_additional_allocations"`
	NewAdditionalAllocations JSON       `db:"new_additional_allocations" json:"new_additional_allocations"`
	Archived                 bool       `db:"archived" json:"archived"`
	CreatedAt                *time.Time `db:"created_at" json:"created_at"`
	UpdatedAt                *time.Time `db:"updated_at" json:"updated_at"`
}

// ActivityLog is a row of `activity_logs`.
type ActivityLog struct {
	ID          uint64    `db:"id" json:"id"`
	Batch       *string   `db:"batch" json:"batch"`
	Event       string    `db:"event" json:"event"`
	IP          string    `db:"ip" json:"ip"`
	Description *string   `db:"description" json:"description"`
	ActorType   *string   `db:"actor_type" json:"-"`
	ActorID     *uint64   `db:"actor_id" json:"-"`
	APIKeyID    *uint32   `db:"api_key_id" json:"-"`
	Properties  JSON      `db:"properties" json:"properties"`
	Timestamp   time.Time `db:"timestamp" json:"timestamp"`
}

// ActivityLogSubject is a row of `activity_log_subjects`.
type ActivityLogSubject struct {
	ID            uint64 `db:"id" json:"id"`
	ActivityLogID uint64 `db:"activity_log_id" json:"activity_log_id"`
	SubjectType   string `db:"subject_type" json:"subject_type"`
	SubjectID     uint64 `db:"subject_id" json:"subject_id"`
}

// Setting is a row of `settings`, a panel-wide key/value setting.
type Setting struct {
	ID    uint32 `db:"id" json:"id"`
	Key   string `db:"key" json:"key"`
	Value string `db:"value" json:"value"`
}
