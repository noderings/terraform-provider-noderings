data "noderings_domain" "example" {
  name = "example.com"
}

output "expires_at" {
  value = data.noderings_domain.example.expires_at
}
