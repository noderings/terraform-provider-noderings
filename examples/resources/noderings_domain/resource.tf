# Registering a domain charges the organization's default card (or
# payment_method_id). Destroying the resource only turns auto-renew off and
# removes the domain from the state; the domain stays registered.
resource "noderings_domain" "example" {
  name                  = "example.com"
  years                 = 1
  registrant_contact_id = noderings_domain_contact.owner.id

  # Read and accept the NodeRings Domain Registration Terms; there is no
  # implicit acceptance.
  accept_terms_version = "2026-12-01"

  # Auto-renew charges the card before the domain expires.
  auto_renew  = true
  mit_consent = true

  # NodeRings DNS (the default) creates a DNS zone for the domain.
  use_noderings_dns = true
  dnssec            = true

  lifecycle {
    prevent_destroy = true
  }
}

# Records go into the zone NodeRings created for the domain.
resource "noderings_dns_record" "www" {
  zone_id = noderings_domain.example.dns_zone_id
  name    = "www"
  type    = "A"
  ttl     = 300
  records = ["203.0.113.10"]
}

# A domain that uses other nameservers.
resource "noderings_domain" "elsewhere" {
  name                  = "example.dev"
  registrant_contact_id = noderings_domain_contact.owner.id
  accept_terms_version  = "2026-12-01"
  auto_renew            = false

  use_noderings_dns = false
  nameservers       = ["ns1.example.net", "ns2.example.net"]
}
