resource "noderings_domain_contact" "owner" {
  first_name  = "Ada"
  last_name   = "Lovelace"
  email       = "ada@example.com"
  phone       = "+31201234567"
  street      = "Main Street 1"
  city        = "Amsterdam"
  postal_code = "1011AA"
  country     = "NL"
  is_default  = true

  # Validate the contact for the TLDs you register with it.
  tlds = ["com", "dev"]
}
