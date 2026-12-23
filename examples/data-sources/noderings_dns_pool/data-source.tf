data "noderings_dns_pool" "app" {
  fqdn = "app.example.com"
}

# What the record answers with right now.
output "app_answers" {
  value = data.noderings_dns_pool.app.published
}
