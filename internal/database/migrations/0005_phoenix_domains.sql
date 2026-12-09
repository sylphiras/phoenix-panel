-- Domain manager: DNS zones the panel can edit through a DNS provider, and
-- the subdomains server owners link to their servers. New phoenix_* tables
-- only; no Pterodactyl table changes.

-- A domain whose DNS the panel manages. The provider credential (such as a
-- Cloudflare API token) is encrypted with the APP_KEY. allow_servers lets
-- server owners create subdomains of it.
CREATE TABLE IF NOT EXISTS `phoenix_dns_zones` (
  `id` int(10) unsigned NOT NULL AUTO_INCREMENT,
  `domain` varchar(191) NOT NULL,
  `provider` varchar(32) NOT NULL,
  `provider_zone_id` varchar(191) NOT NULL,
  `credential` text NOT NULL,
  `allow_servers` tinyint(1) NOT NULL DEFAULT 1,
  `created_at` timestamp NULL DEFAULT NULL,
  `updated_at` timestamp NULL DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `phoenix_dns_zones_domain_unique` (`domain`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- A subdomain of a zone that points at a server's allocation. There is no
-- foreign key on server_id: when a server is deleted the domain manager
-- still needs the row to remove the records from the provider.
-- allocation_id NULL follows the server's primary allocation.
CREATE TABLE IF NOT EXISTS `phoenix_server_domains` (
  `id` int(10) unsigned NOT NULL AUTO_INCREMENT,
  `server_id` int(10) unsigned NOT NULL,
  `zone_id` int(10) unsigned NOT NULL,
  `subdomain` varchar(63) NOT NULL,
  `allocation_id` int(10) unsigned DEFAULT NULL,
  `srv_service` varchar(32) DEFAULT NULL,
  `record_type` varchar(8) DEFAULT NULL,
  `record_id` varchar(191) DEFAULT NULL,
  `record_target` varchar(191) DEFAULT NULL,
  `srv_record_id` varchar(191) DEFAULT NULL,
  `srv_port` int(10) unsigned DEFAULT NULL,
  `last_error` varchar(191) DEFAULT NULL,
  `synced_at` timestamp NULL DEFAULT NULL,
  `created_at` timestamp NULL DEFAULT NULL,
  `updated_at` timestamp NULL DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `phoenix_server_domains_zone_subdomain_unique` (`zone_id`, `subdomain`),
  KEY `phoenix_server_domains_server_id_index` (`server_id`),
  CONSTRAINT `phoenix_server_domains_zone_id_foreign` FOREIGN KEY (`zone_id`) REFERENCES `phoenix_dns_zones` (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
