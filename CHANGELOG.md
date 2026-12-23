# Changelog

## [0.3.0](https://github.com/noderings/terraform-provider-noderings/compare/v0.2.0...v0.3.0) (2026-12-23)


### FEATURES

* domain registration resources and data sources ([#16](https://github.com/noderings/terraform-provider-noderings/issues/16)) ([b0fddad](https://github.com/noderings/terraform-provider-noderings/commit/b0fddaddd7714cc20bb04c1314c04953db844d84))


### DOCUMENTATION

* link the official Go SDK in the README ([#14](https://github.com/noderings/terraform-provider-noderings/issues/14)) ([63baf7f](https://github.com/noderings/terraform-provider-noderings/commit/63baf7fc19f6fa35fda66cc709a974bc572caa16))
* tidy README header and add links ([31c1fb2](https://github.com/noderings/terraform-provider-noderings/commit/31c1fb21ba5597b4e14c6cab5bbb30e717f7d299))

## [0.2.0](https://github.com/noderings/terraform-provider-noderings/compare/v0.1.2...v0.2.0) (2026-11-26)


### FEATURES

* choose a marketplace offer's provider by name ([#10](https://github.com/noderings/terraform-provider-noderings/issues/10)) ([bf1db8e](https://github.com/noderings/terraform-provider-noderings/commit/bf1db8e088e0369e30c8a2f03852cdbe39ef8225))

## [0.1.2](https://github.com/noderings/terraform-provider-noderings/compare/v0.1.1...v0.1.2) (2026-11-26)


### DOCUMENTATION

* remove game-servers wording from provider overview ([#8](https://github.com/noderings/terraform-provider-noderings/issues/8)) ([fcd9531](https://github.com/noderings/terraform-provider-noderings/commit/fcd95312cbd14dc743306f4a81f128e5c2bdd74f))

## [0.1.1](https://github.com/noderings/terraform-provider-noderings/compare/v0.1.0...v0.1.1) (2026-11-25)


### DOCUMENTATION

* add community health files ([3f025c1](https://github.com/noderings/terraform-provider-noderings/commit/3f025c1469ea757e3e8898a26dd52d1fc23efccb))
* add README badges and a link to the how-to guide ([58c7608](https://github.com/noderings/terraform-provider-noderings/commit/58c7608ff9070a9b1bdf8910d8e3fd19734facef))
* describe NodeRings as a marketplace for any infrastructure ([#3](https://github.com/noderings/terraform-provider-noderings/issues/3)) ([998cefb](https://github.com/noderings/terraform-provider-noderings/commit/998cefbf113d9059f1cf7ebc2b96be902f403b3a))

## 0.1.0 (November 23, 2026)

FEATURES:

* **New Resource:** `noderings_dns_geo_record`
* **New Resource:** `noderings_dns_record`
* **New Resource:** `noderings_dns_zone`
* **New Resource:** `noderings_dns_zone_dnssec`
* **New Resource:** `noderings_environment_variable`
* **New Resource:** `noderings_firewall_address_group`
* **New Resource:** `noderings_firewall_ruleset`
* **New Resource:** `noderings_firewall_ruleset_attachment`
* **New Resource:** `noderings_firewall_ruleset_rules`
* **New Resource:** `noderings_game_server`
* **New Resource:** `noderings_game_server_allocation`
* **New Resource:** `noderings_game_server_backup`
* **New Resource:** `noderings_game_server_database`
* **New Resource:** `noderings_game_server_schedule`
* **New Resource:** `noderings_group`
* **New Resource:** `noderings_group_membership`
* **New Resource:** `noderings_role`
* **New Resource:** `noderings_role_assignment`
* **New Resource:** `noderings_secret`
* **New Resource:** `noderings_ssh_key`
* **New Resource:** `noderings_virtual_machine`
* **New Resource:** `noderings_virtual_machine_additional_ip`
* **New Resource:** `noderings_virtual_machine_backup`
* **New Resource:** `noderings_virtual_machine_snapshot`
* **New Data Source:** `noderings_credit_balance`
* **New Data Source:** `noderings_distros`
* **New Data Source:** `noderings_dns_zone`
* **New Data Source:** `noderings_entitlements`
* **New Data Source:** `noderings_firewall_address_group`
* **New Data Source:** `noderings_firewall_ruleset`
* **New Data Source:** `noderings_firewall_rulesets`
* **New Data Source:** `noderings_game_server`
* **New Data Source:** `noderings_game_server_games`
* **New Data Source:** `noderings_game_server_resources`
* **New Data Source:** `noderings_game_server_startup`
* **New Data Source:** `noderings_game_servers`
* **New Data Source:** `noderings_instant_app`
* **New Data Source:** `noderings_instant_apps`
* **New Data Source:** `noderings_marketplace_addon`
* **New Data Source:** `noderings_marketplace_offer`
* **New Data Source:** `noderings_marketplace_offers`
* **New Data Source:** `noderings_marketplace_plan`
* **New Data Source:** `noderings_marketplace_plan_codes`
* **New Data Source:** `noderings_marketplace_provider`
* **New Data Source:** `noderings_marketplace_providers`
* **New Data Source:** `noderings_marketplace_regions`
* **New Data Source:** `noderings_organization`
* **New Data Source:** `noderings_permission`
* **New Data Source:** `noderings_permissions`
* **New Data Source:** `noderings_role`
* **New Data Source:** `noderings_roles`
* **New Data Source:** `noderings_ssh_key`
* **New Data Source:** `noderings_storefront`
* **New Data Source:** `noderings_subscription`
* **New Data Source:** `noderings_users`
* **New Data Source:** `noderings_virtual_machine`
* **New Data Source:** `noderings_virtual_machine_backups`
* **New Data Source:** `noderings_virtual_machine_snapshots`
* **New Data Source:** `noderings_virtual_machine_tags`
* **New Data Source:** `noderings_virtual_machines`
