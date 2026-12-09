-- Minecraft version switches: one row per switch a user started, so the
-- panel can show the version a server runs, the progress of a running
-- switch and a short history.
CREATE TABLE IF NOT EXISTS `phoenix_version_changes` (
  `id` bigint(20) unsigned NOT NULL AUTO_INCREMENT,
  `server_id` int(10) unsigned NOT NULL,
  `user_id` int(10) unsigned DEFAULT NULL,
  `loader` varchar(32) NOT NULL,
  `version` varchar(64) NOT NULL,
  `build_id` bigint(20) unsigned DEFAULT NULL,
  `build_name` varchar(191) NOT NULL DEFAULT '',
  `java` smallint(5) unsigned DEFAULT NULL,
  `image` varchar(191) DEFAULT NULL,
  `backup_uuid` char(36) DEFAULT NULL,
  `status` varchar(16) NOT NULL,
  `error` varchar(500) DEFAULT NULL,
  `created_at` timestamp NULL DEFAULT NULL,
  `updated_at` timestamp NULL DEFAULT NULL,
  `finished_at` timestamp NULL DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `phoenix_version_changes_server_id_index` (`server_id`, `id`),
  CONSTRAINT `phoenix_version_changes_server_id_foreign` FOREIGN KEY (`server_id`) REFERENCES `servers` (`id`) ON DELETE CASCADE,
  CONSTRAINT `phoenix_version_changes_user_id_foreign` FOREIGN KEY (`user_id`) REFERENCES `users` (`id`) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
