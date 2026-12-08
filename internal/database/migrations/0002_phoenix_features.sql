-- Phoenix-only features. Everything lives in new phoenix_* tables so the
-- Pterodactyl tables stay exactly as upstream creates them, and a panel
-- switched back to Pterodactyl simply ignores these.

-- Settings that only Phoenix reads (branding, SSO, server splitting, node
-- health). Pterodactyl's own settings stay in `settings`.
CREATE TABLE IF NOT EXISTS `phoenix_settings` (
  `key` varchar(191) NOT NULL,
  `value` text NOT NULL,
  PRIMARY KEY (`key`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- Accounts at Discord, Google or GitHub linked to a panel user.
CREATE TABLE IF NOT EXISTS `phoenix_user_sso` (
  `id` int(10) unsigned NOT NULL AUTO_INCREMENT,
  `user_id` int(10) unsigned NOT NULL,
  `provider` varchar(32) NOT NULL,
  `provider_user_id` varchar(191) NOT NULL,
  `email` varchar(191) DEFAULT NULL,
  `display_name` varchar(191) DEFAULT NULL,
  `created_at` timestamp NULL DEFAULT NULL,
  `last_used_at` timestamp NULL DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `phoenix_user_sso_provider_unique` (`provider`, `provider_user_id`),
  UNIQUE KEY `phoenix_user_sso_user_provider_unique` (`user_id`, `provider`),
  CONSTRAINT `phoenix_user_sso_user_id_foreign` FOREIGN KEY (`user_id`) REFERENCES `users` (`id`) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- Servers created by splitting another server's resources.
CREATE TABLE IF NOT EXISTS `phoenix_server_splits` (
  `server_id` int(10) unsigned NOT NULL,
  `parent_id` int(10) unsigned NOT NULL,
  `created_at` timestamp NULL DEFAULT NULL,
  PRIMARY KEY (`server_id`),
  KEY `phoenix_server_splits_parent_id_index` (`parent_id`),
  CONSTRAINT `phoenix_server_splits_server_id_foreign` FOREIGN KEY (`server_id`) REFERENCES `servers` (`id`) ON DELETE CASCADE,
  CONSTRAINT `phoenix_server_splits_parent_id_foreign` FOREIGN KEY (`parent_id`) REFERENCES `servers` (`id`) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- The latest health check of each node.
CREATE TABLE IF NOT EXISTS `phoenix_node_status` (
  `node_id` int(10) unsigned NOT NULL,
  `online` tinyint(1) NOT NULL DEFAULT 0,
  `checked_at` timestamp NULL DEFAULT NULL,
  `online_since` timestamp NULL DEFAULT NULL,
  `last_online_at` timestamp NULL DEFAULT NULL,
  `latency_ms` int(10) unsigned DEFAULT NULL,
  `version` varchar(191) DEFAULT NULL,
  `stats` text DEFAULT NULL,
  `error` varchar(191) DEFAULT NULL,
  PRIMARY KEY (`node_id`),
  CONSTRAINT `phoenix_node_status_node_id_foreign` FOREIGN KEY (`node_id`) REFERENCES `nodes` (`id`) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- Check history for uptime percentages, pruned after a week.
CREATE TABLE IF NOT EXISTS `phoenix_node_checks` (
  `id` bigint(20) unsigned NOT NULL AUTO_INCREMENT,
  `node_id` int(10) unsigned NOT NULL,
  `checked_at` timestamp NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `online` tinyint(1) NOT NULL,
  `latency_ms` int(10) unsigned DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `phoenix_node_checks_node_checked_index` (`node_id`, `checked_at`),
  CONSTRAINT `phoenix_node_checks_node_id_foreign` FOREIGN KEY (`node_id`) REFERENCES `nodes` (`id`) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
