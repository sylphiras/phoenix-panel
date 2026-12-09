-- Resource history for the server graphs, and webhook alerts. New
-- phoenix_* tables only; no Pterodactyl table changes.

-- One sample of a server's resource use, taken from Wings on an interval
-- and pruned after the configured retention. Network counters are Wings'
-- cumulative totals; rates are worked out when the history is read.
CREATE TABLE IF NOT EXISTS `phoenix_server_stats` (
  `id` bigint(20) unsigned NOT NULL AUTO_INCREMENT,
  `server_id` int(10) unsigned NOT NULL,
  `recorded_at` timestamp NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `state` varchar(16) NOT NULL,
  `cpu` decimal(8,2) NOT NULL DEFAULT 0,
  `memory_bytes` bigint(20) unsigned NOT NULL DEFAULT 0,
  `memory_limit_bytes` bigint(20) unsigned NOT NULL DEFAULT 0,
  `disk_bytes` bigint(20) unsigned NOT NULL DEFAULT 0,
  `rx_bytes` bigint(20) unsigned NOT NULL DEFAULT 0,
  `tx_bytes` bigint(20) unsigned NOT NULL DEFAULT 0,
  `uptime_ms` bigint(20) unsigned NOT NULL DEFAULT 0,
  PRIMARY KEY (`id`),
  KEY `phoenix_server_stats_server_recorded_index` (`server_id`, `recorded_at`),
  KEY `phoenix_server_stats_recorded_at_index` (`recorded_at`),
  CONSTRAINT `phoenix_server_stats_server_id_foreign` FOREIGN KEY (`server_id`) REFERENCES `servers` (`id`) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- Discord or JSON webhooks that receive alerts. server_id NULL is a
-- panel-wide webhook managed by administrators; otherwise it belongs to
-- one server and is managed by its owner. The URL is encrypted with the
-- APP_KEY. A NULL threshold uses the panel default.
CREATE TABLE IF NOT EXISTS `phoenix_alert_webhooks` (
  `id` int(10) unsigned NOT NULL AUTO_INCREMENT,
  `server_id` int(10) unsigned DEFAULT NULL,
  `name` varchar(191) NOT NULL,
  `url` text NOT NULL,
  `format` varchar(16) NOT NULL DEFAULT 'discord',
  `events` varchar(191) NOT NULL,
  `cpu_threshold` smallint(5) unsigned DEFAULT NULL,
  `memory_threshold` smallint(5) unsigned DEFAULT NULL,
  `disk_threshold` smallint(5) unsigned DEFAULT NULL,
  `enabled` tinyint(1) NOT NULL DEFAULT 1,
  `last_sent_at` timestamp NULL DEFAULT NULL,
  `last_status` smallint(5) unsigned DEFAULT NULL,
  `last_error` varchar(191) DEFAULT NULL,
  `created_at` timestamp NULL DEFAULT NULL,
  `updated_at` timestamp NULL DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `phoenix_alert_webhooks_server_id_index` (`server_id`),
  CONSTRAINT `phoenix_alert_webhooks_server_id_foreign` FOREIGN KEY (`server_id`) REFERENCES `servers` (`id`) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- Alerts that were sent, for the alert history lists.
CREATE TABLE IF NOT EXISTS `phoenix_alert_log` (
  `id` bigint(20) unsigned NOT NULL AUTO_INCREMENT,
  `server_id` int(10) unsigned DEFAULT NULL,
  `node_id` int(10) unsigned DEFAULT NULL,
  `event` varchar(32) NOT NULL,
  `title` varchar(191) NOT NULL,
  `message` text NOT NULL,
  `created_at` timestamp NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  KEY `phoenix_alert_log_server_id_index` (`server_id`, `created_at`),
  KEY `phoenix_alert_log_created_at_index` (`created_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
