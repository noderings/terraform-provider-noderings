data "noderings_domain_availability" "candidates" {
  names = ["evergreen-coffee.com", "evergreen-coffee.dev"]
}

output "available" {
  value = data.noderings_domain_availability.candidates.available_names
}

output "prices" {
  value = { for r in data.noderings_domain_availability.candidates.results : r.name => r.first_year_price if r.available }
}
