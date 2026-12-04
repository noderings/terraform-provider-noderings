package domain_test

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/noderings/terraform-provider-noderings/internal/acctest"
	"github.com/noderings/terraform-provider-noderings/internal/fakeapi"
	"github.com/noderings/terraform-provider-noderings/internal/service/domain"
)

func TestMain(m *testing.M) {
	if !acctest.Live() {
		domain.PollInterval = 5 * time.Millisecond
		domain.MaxPollInterval = 20 * time.Millisecond
	}
	os.Exit(m.Run())
}

const contactAddr = "noderings_domain_contact.owner"
const domainAddr = "noderings_domain.test"

func contactConfig(extra string) string {
	return fmt.Sprintf(`
resource "noderings_domain_contact" "owner" {
  first_name  = "Ada"
  last_name   = "Lovelace"
  email       = "ada@example.com"
  phone       = "+31201234567"
  street      = "Main Street 1"
  city        = "Amsterdam"
  postal_code = "1011AA"
  country     = "NL"
  %s
}
`, extra)
}

func domainConfig(name, extra string) string {
	if !strings.Contains(extra, "mit_consent") {
		extra = "mit_consent = true\n" + extra
	}
	return contactConfig("") + fmt.Sprintf(`
resource "noderings_domain" "test" {
  name                  = %q
  registrant_contact_id = noderings_domain_contact.owner.id
  accept_terms_version  = %q
  %s
}
`, name, fakeapi.DomainTermsVersion, extra)
}

// --- noderings_domain_contact ---

func TestDomainContactResource(t *testing.T) {
	env := acctest.New(t)
	env.RequireFake(t)
	env.Run(t, resource.TestCase{
		Steps: []resource.TestStep{
			{
				Config: env.Config(contactConfig(`extension_data = jsonencode({ us = { nexus_category = "C11" } })`)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(contactAddr, "id"),
					resource.TestCheckResourceAttr(contactAddr, "kind", "individual"),
					resource.TestCheckResourceAttr(contactAddr, "country", "NL"),
					resource.TestCheckResourceAttr(contactAddr, "domain_count", "0"),
					resource.TestCheckResourceAttr(contactAddr, "email_verified", "false"),
				),
			},
			{ResourceName: contactAddr, ImportState: true, ImportStateVerify: true},
			{
				Config: env.Config(contactConfig(`
  kind         = "organization"
  organization = "Analytical Engines Ltd"
  label        = "Company"`)),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(contactAddr, plancheck.ResourceActionUpdate)}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(contactAddr, "kind", "organization"),
					resource.TestCheckResourceAttr(contactAddr, "organization", "Analytical Engines Ltd"),
					resource.TestCheckNoResourceAttr(contactAddr, "extension_data"),
				),
			},
		},
	})
}

func TestDomainContactRejectsBadCountry(t *testing.T) {
	env := acctest.New(t)
	env.Run(t, resource.TestCase{
		Steps: []resource.TestStep{{
			Config:      env.Config(`resource "noderings_domain_contact" "x" {` + "\n" + `first_name = "A"` + "\n" + `last_name = "B"` + "\n" + `email = "a@example.com"` + "\n" + `phone = "+3120"` + "\n" + `street = "S"` + "\n" + `city = "C"` + "\n" + `country = "nl"` + "\n}"),
			ExpectError: regexp.MustCompile(`two-letter upper-case country code`),
		}},
	})
}

// --- noderings_domain ---

func TestDomainResourceLifecycle(t *testing.T) {
	env := acctest.New(t)
	env.RequireFake(t)
	name := "tf-acc-example.com"
	env.Run(t, resource.TestCase{
		CheckDestroy: func(*terraform.State) error {
			// Destroy only forgets the domain: it stays registered, with auto-renew off.
			d := env.Fake.RegisteredDomain(name)
			if d == nil {
				return fmt.Errorf("domain was deleted")
			}
			if d["autoRenew"] != false {
				return fmt.Errorf("auto-renew still on after destroy")
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: env.Config(domainConfig(name, "")),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(domainAddr, "id", name),
					resource.TestCheckResourceAttr(domainAddr, "tld", "com"),
					resource.TestCheckResourceAttr(domainAddr, "state", "active"),
					resource.TestCheckResourceAttr(domainAddr, "auto_renew", "true"),
					resource.TestCheckResourceAttr(domainAddr, "transfer_lock", "true"),
					resource.TestCheckResourceAttr(domainAddr, "privacy", "false"),
					resource.TestCheckResourceAttr(domainAddr, "use_noderings_dns", "true"),
					resource.TestCheckResourceAttr(domainAddr, "nameservers.#", "2"),
					resource.TestCheckResourceAttr(domainAddr, "nameservers.0", "ans1.nrings.io"),
					resource.TestCheckResourceAttr(domainAddr, "dnssec", "false"),
					resource.TestCheckResourceAttr(domainAddr, "registrar_name", "Openprovider"),
					resource.TestCheckResourceAttrSet(domainAddr, "dns_zone_id"),
					resource.TestCheckResourceAttrSet(domainAddr, "order_id"),
					resource.TestCheckResourceAttrSet(domainAddr, "expires_at"),
					resource.TestCheckResourceAttrPair(domainAddr, "registrant_contact_id", contactAddr, "id"),
					func(s *terraform.State) error {
						if d := env.Fake.RegisteredDomain(name); d == nil || d["renewalPaymentMethodId"] != nil {
							return fmt.Errorf("unexpected domain %v", d)
						}
						return nil
					},
				),
			},
			// The registered contact now counts one domain.
			{
				Config:   env.Config(domainConfig(name, "")),
				PlanOnly: true,
			},
			{
				ResourceName:            domainAddr,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"accept_terms_version", "order_id"},
			},
			{
				Config: env.Config(domainConfig(name, `
  use_noderings_dns = false
  nameservers       = ["ns1.example.net", "ns2.example.net"]
  auto_renew        = false
  privacy           = true
  payment_method_id = "`+fakeapi.DomainCardID+`"`)),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(domainAddr, plancheck.ResourceActionUpdate)}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(domainAddr, "use_noderings_dns", "false"),
					resource.TestCheckResourceAttr(domainAddr, "nameservers.1", "ns2.example.net"),
					resource.TestCheckResourceAttr(domainAddr, "auto_renew", "false"),
					resource.TestCheckResourceAttr(domainAddr, "privacy", "true"),
				),
			},
			{
				// Back to NodeRings DNS with DNSSEC and auto-renew.
				Config: env.Config(domainConfig(name, `
  dnssec  = true
  privacy = true`)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(domainAddr, "use_noderings_dns", "true"),
					resource.TestCheckResourceAttr(domainAddr, "nameservers.0", "ans1.nrings.io"),
					resource.TestCheckResourceAttr(domainAddr, "dnssec", "true"),
					resource.TestCheckResourceAttr(domainAddr, "dnssec_status", "pending"),
					resource.TestCheckResourceAttr(domainAddr, "auto_renew", "true"),
				),
			},
			{
				// Unlocking needs the owner to re-authenticate in the console.
				Config:      env.Config(domainConfig(name, "dnssec = true\nprivacy = true\ntransfer_lock = false")),
				ExpectError: regexp.MustCompile(`(?s)confirm their identity.*noderings\.com/organization/domains/tf-acc-example\.com`),
			},
		},
	})
}

func TestDomainResourceCustomNameserversAtCreate(t *testing.T) {
	env := acctest.New(t)
	env.RequireFake(t)
	env.Run(t, resource.TestCase{
		Steps: []resource.TestStep{{
			Config: env.Config(domainConfig("custom-ns.net", `
  use_noderings_dns = false
  nameservers       = ["ns1.example.org", "ns2.example.org"]
  auto_renew        = false
  mit_consent       = false`)),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(domainAddr, "nameservers.0", "ns1.example.org"),
				resource.TestCheckNoResourceAttr(domainAddr, "dns_zone_id"),
				resource.TestCheckResourceAttr(domainAddr, "auto_renew", "false"),
			),
		}},
	})
}

func TestDomainResourcePurchaseErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		domain, extra string
		setup         func(*fakeapi.Server)
		want          string
	}{
		"3-D Secure card": {
			domain: "secure-card.com", extra: `payment_method_id = "` + fakeapi.DomainCard3DSID + `"`,
			want: `(?s)3-D Secure.*https://noderings\.com/domains/checkout/`,
		},
		"requires action": {
			domain: "needs-action.com", setup: (*fakeapi.Server).RequireActionOnNextCheckout,
			want: `(?s)3-D Secure.*https://noderings\.com/domains/checkout/`,
		},
		"taken":          {domain: "taken.com", want: `Domain not available`},
		"registry fails": {domain: "fail-name.com", want: `(?s)registration failed.*registry rejected fail-name\.com`},
		"no card":        {domain: "no-card.com", setup: (*fakeapi.Server).RemoveCards, want: `no saved card`},
	} {
		t.Run(name, func(t *testing.T) {
			env := acctest.New(t)
			env.RequireFake(t)
			if tc.setup != nil {
				tc.setup(env.Fake)
			}
			env.Run(t, resource.TestCase{
				Steps: []resource.TestStep{{
					Config:      env.Config(domainConfig(tc.domain, tc.extra)),
					ExpectError: regexp.MustCompile(tc.want),
				}},
			})
		})
	}
}

func TestDomainResourceTermsVersion(t *testing.T) {
	env := acctest.New(t)
	env.RequireFake(t)
	env.Run(t, resource.TestCase{
		Steps: []resource.TestStep{{
			Config: env.Config(contactConfig("") + `
resource "noderings_domain" "test" {
  name                  = "old-terms.com"
  registrant_contact_id = noderings_domain_contact.owner.id
  accept_terms_version  = "2020-01-01"
  mit_consent           = true
}
`),
			ExpectError: regexp.MustCompile(`accept_terms_version = "` + fakeapi.DomainTermsVersion + `"`),
		}},
	})
}

func TestDomainResourceValidation(t *testing.T) {
	env := acctest.New(t)
	for name, tc := range map[string]struct{ extra, want string }{
		"mit consent":                   {`mit_consent = false`, `Consent to automatic renewal charges`},
		"nameservers needed":            {`use_noderings_dns = false`, `Nameservers required`},
		"nameservers with nodering dns": {`nameservers = ["ns1.example.org", "ns2.example.org"]`, `use_noderings_dns = false`},
		"dnssec custom ns": {`
  use_noderings_dns = false
  nameservers       = ["ns1.example.org", "ns2.example.org"]
  dnssec            = true`, `DNSSEC needs NodeRings DNS`},
	} {
		t.Run(name, func(t *testing.T) {
			env.Run(t, resource.TestCase{
				Steps: []resource.TestStep{{
					Config:      env.Config(domainConfig("valid.com", tc.extra)),
					ExpectError: regexp.MustCompile(tc.want),
				}},
			})
		})
	}
}

func TestDomainRemovedOutOfBand(t *testing.T) {
	env := acctest.New(t)
	env.RequireFake(t)
	env.Run(t, resource.TestCase{
		Steps: []resource.TestStep{{
			Config: env.Config(domainConfig("moved-away.com", "")),
			Check: func(s *terraform.State) error {
				env.Fake.DeleteRegisteredDomainOutOfBand("moved-away.com")
				return nil
			},
			ExpectNonEmptyPlan: true,
		}},
	})
}

// --- data sources ---

func TestDomainDataSources(t *testing.T) {
	env := acctest.New(t)
	env.RequireFake(t)
	env.Run(t, resource.TestCase{
		Steps: []resource.TestStep{{
			Config: env.Config(domainConfig("lookup.com", "") + `
data "noderings_domain" "this" {
  name = noderings_domain.test.name
}

data "noderings_domain_availability" "names" {
  names = ["free-name.com", "taken.com", "lookup.com", "nope.invalidtld"]
  depends_on = [noderings_domain.test]
}

data "noderings_tld_prices" "tech" {
  category = "tech"
}

data "noderings_tld_prices" "featured" {
  featured_only = true
}
`),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.noderings_domain.this", "state", "active"),
				resource.TestCheckResourceAttr("data.noderings_domain.this", "registrant_display_name", "Ada Lovelace"),
				resource.TestCheckResourceAttrPair("data.noderings_domain.this", "dns_zone_id", domainAddr, "dns_zone_id"),
				resource.TestCheckResourceAttr("data.noderings_domain_availability.names", "available_names.#", "1"),
				resource.TestCheckResourceAttr("data.noderings_domain_availability.names", "available_names.0", "free-name.com"),
				resource.TestCheckResourceAttr("data.noderings_domain_availability.names", "results.0.available", "true"),
				resource.TestCheckResourceAttr("data.noderings_domain_availability.names", "results.0.first_year_price", "10.46"),
				resource.TestCheckResourceAttr("data.noderings_domain_availability.names", "results.1.availability", "taken"),
				resource.TestCheckResourceAttr("data.noderings_domain_availability.names", "results.2.owned_by_caller", "true"),
				resource.TestCheckResourceAttr("data.noderings_domain_availability.names", "results.3.availability", "unsupported"),
				resource.TestCheckResourceAttr("data.noderings_tld_prices.tech", "tlds.#", "1"),
				resource.TestCheckResourceAttr("data.noderings_tld_prices.tech", "tlds.0.tld", "dev"),
				resource.TestCheckResourceAttr("data.noderings_tld_prices.tech", "tlds.0.category", "tech"),
				resource.TestCheckResourceAttr("data.noderings_tld_prices.featured", "tlds.#", "2"),
				resource.TestCheckResourceAttr("data.noderings_tld_prices.featured", "tlds.0.renew_price", "12.50"),
				resource.TestCheckResourceAttr("data.noderings_tld_prices.featured", "tlds.0.eligibility", "anyone"),
			),
		}},
	})
}

// The public lookups also run against the real API.
func TestDomainLookupDataSources(t *testing.T) {
	env := acctest.New(t)
	env.Run(t, resource.TestCase{
		Steps: []resource.TestStep{{
			Config: env.Config(`
data "noderings_tld_prices" "all" {}

data "noderings_domain_availability" "x" {
  names = ["` + acctest.RandomName("tf-acc") + `.com"]
}
`),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrSet("data.noderings_tld_prices.all", "tlds.0.tld"),
				resource.TestCheckResourceAttrSet("data.noderings_domain_availability.x", "results.0.availability"),
			),
		}},
	})
}
