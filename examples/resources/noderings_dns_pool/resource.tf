# Failover: answer with the primary while its uptime monitor is up, with the
# backup otherwise. Visitors follow within one to two minutes
# DNS steering is never instant and is not a proxy.
resource "noderings_dns_pool" "app" {
  zone_id = noderings_dns_zone.example.id
  name    = "app"
  type    = "A"
  ttl     = 60

  endpoints = [
    {
      address    = "192.0.2.10"
      label      = "primary"
      priority   = 1
      monitor_id = var.primary_monitor_id
    },
    {
      address    = "198.51.100.10"
      label      = "backup"
      priority   = 2
      monitor_id = var.backup_monitor_id
    },
  ]
}

# Weighted: about nine answers in ten go to the first endpoint. If every
# endpoint is down, answer with a fallback address.
resource "noderings_dns_pool" "api" {
  zone_id  = noderings_dns_zone.example.id
  name     = "api"
  type     = "A"
  mode     = "weighted"
  all_down = "fallback"
  fallback = "203.0.113.50"

  endpoints = [
    { address = "192.0.2.20", weight = 9 },
    { address = "198.51.100.20", weight = 1 },
  ]
}

# Geo: European visitors get the first endpoint, everyone else the second.
# Set drained = true on an endpoint to take it out for maintenance.
resource "noderings_dns_pool" "cdn" {
  zone_id = noderings_dns_zone.example.id
  name    = "cdn"
  type    = "AAAA"
  mode    = "geo"

  endpoints = [
    { address = "2001:db8:1::10", region = "EU" },
    { address = "2001:db8:2::10" },
  ]
}
