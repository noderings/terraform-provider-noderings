data "noderings_tld_prices" "tech" {
  category = "tech"
}

output "tech_renewal_prices" {
  value = { for t in data.noderings_tld_prices.tech.tlds : t.tld => t.renew_price }
}
