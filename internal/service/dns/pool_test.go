package dns_test

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/noderings/terraform-provider-noderings/internal/acctest"
)

// requirePools skips live runs unless the account has DNS Failover, which is
// in early access.
func requirePools(t *testing.T) {
	t.Helper()
	if acctest.Live() && os.Getenv("NODERINGS_ACC_DNS_FAILOVER") != "1" {
		t.Skip("set NODERINGS_ACC_DNS_FAILOVER=1 to run DNS Failover tests against the real API")
	}
}

func poolConfig(domain, body string) string {
	return zoneConfig(domain, "") + fmt.Sprintf(`
resource "noderings_dns_pool" "test" {
  zone_id = noderings_dns_zone.test.id
  name    = "app"
  type    = "A"
%s
}
`, body)
}

const poolTwoEndpoints = `
  endpoints = [
    { address = "203.0.113.20", label = "backup", priority = 2 },
    { address = "203.0.113.10", label = "primary" },
  ]
`

func poolID(s *terraform.State) string {
	return s.RootModule().Resources["noderings_dns_pool.test"].Primary.ID
}

func TestDNSPoolResource(t *testing.T) {
	requirePools(t)
	env := acctest.New(t)
	domain := acctest.TestDomain(t)
	const res = "noderings_dns_pool.test"
	env.Run(t, resource.TestCase{
		Steps: []resource.TestStep{
			{
				Config: env.Config(poolConfig(domain, poolTwoEndpoints)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(res, "id"),
					resource.TestCheckResourceAttr(res, "fqdn", "app."+domain),
					resource.TestCheckResourceAttr(res, "ttl", "60"),
					resource.TestCheckResourceAttr(res, "hold_seconds", "300"),
					resource.TestCheckResourceAttr(res, "enabled", "true"),
					resource.TestCheckResourceAttr(res, "locked", "false"),
					resource.TestCheckResourceAttr(res, "mode", "failover"),
					resource.TestCheckResourceAttr(res, "all_down", "keep"),
					resource.TestCheckResourceAttr(res, "delete_record", "true"),
					resource.TestCheckNoResourceAttr(res, "fallback"),
					resource.TestCheckNoResourceAttr(res, "forced_address"),
					resource.TestCheckResourceAttr(res, "forced_endpoint_id", ""),
					// Endpoints keep the configured order, whatever order the API lists them in.
					resource.TestCheckResourceAttr(res, "endpoints.#", "2"),
					resource.TestCheckResourceAttr(res, "endpoints.0.address", "203.0.113.20"),
					resource.TestCheckResourceAttr(res, "endpoints.0.priority", "2"),
					resource.TestCheckResourceAttr(res, "endpoints.1.address", "203.0.113.10"),
					resource.TestCheckResourceAttr(res, "endpoints.1.priority", "1"),
					resource.TestCheckResourceAttr(res, "endpoints.1.weight", "1"),
					resource.TestCheckResourceAttr(res, "endpoints.1.drained", "false"),
					resource.TestCheckResourceAttrSet(res, "endpoints.0.id"),
					resource.TestCheckResourceAttr(res, "published.#", "1"),
					resource.TestCheckResourceAttr(res, "published.0", "203.0.113.10"),
				),
			},
			{
				// The same configuration plans no change.
				Config:             env.Config(poolConfig(domain, poolTwoEndpoints)),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// Drain the primary, add an endpoint, change the timings: one update in place.
				Config: env.Config(poolConfig(domain, `
  ttl          = 120
  hold_seconds = 0
  endpoints = [
    { address = "203.0.113.20", label = "backup", priority = 2 },
    { address = "203.0.113.10", label = "primary", drained = true },
    { address = "203.0.113.30", priority = 3 },
  ]
`)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(res, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "ttl", "120"),
					resource.TestCheckResourceAttr(res, "hold_seconds", "0"),
					resource.TestCheckResourceAttr(res, "endpoints.#", "3"),
					resource.TestCheckResourceAttr(res, "endpoints.1.drained", "true"),
					resource.TestCheckResourceAttr(res, "published.0", "203.0.113.20"),
				),
			},
			{
				// Force an endpoint, lock the pool, switch to weighted with a fallback.
				Config: env.Config(poolConfig(domain, `
  ttl            = 120
  mode           = "weighted"
  all_down       = "fallback"
  fallback       = "203.0.113.99"
  locked         = true
  forced_address = "203.0.113.30"
  endpoints = [
    { address = "203.0.113.20", weight = 10 },
    { address = "203.0.113.30", weight = 1 },
  ]
`)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "mode", "weighted"),
					resource.TestCheckResourceAttr(res, "fallback", "203.0.113.99"),
					resource.TestCheckResourceAttr(res, "locked", "true"),
					resource.TestCheckResourceAttr(res, "hold_seconds", "300"),
					resource.TestCheckResourceAttr(res, "forced_address", "203.0.113.30"),
					resource.TestCheckResourceAttrPair(res, "forced_endpoint_id", res, "endpoints.1.id"),
					resource.TestCheckResourceAttr(res, "endpoints.#", "2"),
					resource.TestCheckResourceAttr(res, "endpoints.0.weight", "10"),
					resource.TestCheckResourceAttr(res, "status", "forced"),
				),
			},
			{
				ResourceName:      res,
				ImportState:       true,
				ImportStateVerify: true,
				// Import lists endpoints in the API's order; a live record may change between reads.
				ImportStateVerifyIgnore: []string{"published", "status"},
			},
			{
				Config: env.Config(poolConfig(domain, poolTwoEndpoints) + `
data "noderings_dns_pool" "by_name" {
  fqdn = noderings_dns_pool.test.fqdn
}

data "noderings_dns_pool" "by_id" {
  id = noderings_dns_pool.test.id
}
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.noderings_dns_pool.by_name", "id", res, "id"),
					resource.TestCheckResourceAttrPair("data.noderings_dns_pool.by_id", "fqdn", res, "fqdn"),
					resource.TestCheckResourceAttr("data.noderings_dns_pool.by_id", "type", "A"),
					resource.TestCheckResourceAttr("data.noderings_dns_pool.by_id", "zone_name", domain),
					resource.TestCheckResourceAttr("data.noderings_dns_pool.by_id", "locked", "false"),
					resource.TestCheckResourceAttr("data.noderings_dns_pool.by_id", "forced_endpoint_id", ""),
					// The data source lists endpoints as the API does: by priority, then address.
					resource.TestCheckResourceAttr("data.noderings_dns_pool.by_id", "endpoints.#", "2"),
					resource.TestCheckResourceAttr("data.noderings_dns_pool.by_id", "endpoints.0.address", "203.0.113.10"),
					resource.TestCheckResourceAttr("data.noderings_dns_pool.by_id", "endpoints.0.healthy", "true"),
					resource.TestCheckResourceAttr("data.noderings_dns_pool.by_id", "endpoints.0.serving", "true"),
					resource.TestCheckResourceAttr("data.noderings_dns_pool.by_id", "endpoints.1.serving", "false"),
				),
			},
		},
	})
}

// Settings a new pool cannot be created with (disabled, forced, no hold time)
// are applied right after the create.
func TestDNSPoolCreateWithSwitches(t *testing.T) {
	requirePools(t)
	env := acctest.New(t)
	domain := acctest.TestDomain(t)
	const res = "noderings_dns_pool.test"
	env.Run(t, resource.TestCase{
		Steps: []resource.TestStep{{
			Config: env.Config(poolConfig(domain, `
  enabled        = false
  hold_seconds   = 0
  forced_address = "203.0.113.20"
  endpoints = [
    { address = "203.0.113.10" },
    { address = "203.0.113.20", priority = 2 },
  ]
`)),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(res, "enabled", "false"),
				resource.TestCheckResourceAttr(res, "hold_seconds", "0"),
				resource.TestCheckResourceAttr(res, "status", "disabled"),
				resource.TestCheckResourceAttrPair(res, "forced_endpoint_id", res, "endpoints.1.id"),
			),
		}},
	})
}

func TestDNSPoolGeoAndCNAME(t *testing.T) {
	requirePools(t)
	env := acctest.New(t)
	domain := acctest.TestDomain(t)
	env.Run(t, resource.TestCase{
		Steps: []resource.TestStep{{
			Config: env.Config(zoneConfig(domain, "") + `
resource "noderings_dns_pool" "geo" {
  zone_id = noderings_dns_zone.test.id
  name    = "geo"
  type    = "AAAA"
  mode    = "geo"
  endpoints = [
    { address = "2001:DB8::10", region = "EU" },
    { address = "2001:db8::20" },
  ]
}

resource "noderings_dns_pool" "cname" {
  zone_id = noderings_dns_zone.test.id
  name    = "www"
  type    = "CNAME"
  endpoints = [
    { address = "Primary.Example.NET." },
    { address = "backup.example.net", priority = 2 },
  ]
}
`),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("noderings_dns_pool.geo", "endpoints.0.region", "EU"),
				resource.TestCheckResourceAttr("noderings_dns_pool.geo", "endpoints.1.region", ""),
				// Addresses stay as written; the API stores them in canonical form.
				resource.TestCheckResourceAttr("noderings_dns_pool.geo", "endpoints.0.address", "2001:DB8::10"),
				resource.TestCheckResourceAttr("noderings_dns_pool.geo", "published.#", "2"),
				resource.TestCheckResourceAttr("noderings_dns_pool.cname", "endpoints.0.address", "Primary.Example.NET."),
				resource.TestCheckResourceAttr("noderings_dns_pool.cname", "published.0", "primary.example.net"),
			),
		}},
	})
}

func TestDNSPoolValidation(t *testing.T) {
	env := acctest.New(t)
	cases := map[string]struct{ body, want string }{
		"cname mode":       {`type = "CNAME"` + "\n" + `mode = "weighted"` + "\n" + `endpoints = [{ address = "a.example.net" }]`, `CNAME pools only fail over`},
		"cname address":    {`type = "CNAME"` + "\n" + `endpoints = [{ address = "203.0.113.10" }]`, `is an IP address`},
		"family":           {`type = "A"` + "\n" + `endpoints = [{ address = "2001:db8::1" }]`, `needs IPv4 addresses`},
		"private":          {`type = "A"` + "\n" + `endpoints = [{ address = "10.0.0.1" }]`, `not a public address`},
		"duplicate":        {`type = "AAAA"` + "\n" + `endpoints = [{ address = "2001:db8::1" }, { address = "2001:DB8:0::1" }]`, `listed twice`},
		"region mode":      {`type = "A"` + "\n" + `endpoints = [{ address = "203.0.113.10", region = "EU" }]`, `Region needs geo mode`},
		"region value":     {`type = "A"` + "\n" + `mode = "geo"` + "\n" + `endpoints = [{ address = "203.0.113.10", region = "Europe" }]`, `value must be one of`},
		"missing fallback": {`type = "A"` + "\n" + `all_down = "fallback"` + "\n" + `endpoints = [{ address = "203.0.113.10" }]`, `Missing fallback`},
		"unused fallback":  {`type = "A"` + "\n" + `fallback = "203.0.113.9"` + "\n" + `endpoints = [{ address = "203.0.113.10" }]`, `Unused fallback`},
		"forced":           {`type = "A"` + "\n" + `forced_address = "203.0.113.9"` + "\n" + `endpoints = [{ address = "203.0.113.10" }]`, `Unknown forced address`},
		"no endpoints":     {`type = "A"` + "\n" + `endpoints = []`, `at least 1`},
		"limits":           {`type = "A"` + "\n" + `ttl = 10` + "\n" + `endpoints = [{ address = "203.0.113.10", weight = 2000, priority = 0 }]`, `(between 30 and 300|between 1 and 1000|between 1 and 100)`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			env.Run(t, resource.TestCase{
				Steps: []resource.TestStep{{
					Config: env.Config(zoneConfig("pool.example.com", "") + `
resource "noderings_dns_pool" "test" {
  zone_id = noderings_dns_zone.test.id
  name    = "app"
  ` + c.body + `
}
`),
					PlanOnly:    true,
					ExpectError: regexp.MustCompile(c.want),
				}},
			})
		})
	}
}

// DNS Failover is in early access: an organization without it gets a clear error.
func TestDNSPoolNotAvailable(t *testing.T) {
	env := acctest.New(t)
	env.RequireFake(t)
	env.Fake.SetDNSFailoverAvailable(false)
	env.Run(t, resource.TestCase{
		Steps: []resource.TestStep{
			{
				Config:      env.Config(poolConfig("closed.example.com", poolTwoEndpoints)),
				ExpectError: regexp.MustCompile(`(?s)not available for this organization.*early access`),
			},
			{
				Config: env.Config(`
data "noderings_dns_pool" "x" {
  fqdn = "app.closed.example.com"
}
`),
				ExpectError: regexp.MustCompile(`DNS Failover is not available`),
			},
		},
	})
}

func TestDNSPoolAlreadyExists(t *testing.T) {
	env := acctest.New(t)
	env.RequireFake(t)
	env.Run(t, resource.TestCase{
		Steps: []resource.TestStep{
			{Config: env.Config(poolConfig("dup.example.com", poolTwoEndpoints))},
			{
				Config: env.Config(poolConfig("dup.example.com", poolTwoEndpoints) + `
resource "noderings_dns_pool" "again" {
  zone_id   = noderings_dns_zone.test.id
  name      = "app"
  type      = "A"
  endpoints = [{ address = "203.0.113.40" }]
}
`),
				ExpectError: regexp.MustCompile(`(?s)already has a pool.*terraform import`),
			},
		},
	})
}

// A failover changes computed state only; a removed pool is planned again.
func TestDNSPoolOutOfBand(t *testing.T) {
	env := acctest.New(t)
	env.RequireFake(t)
	domain := acctest.TestDomain(t)
	const res = "noderings_dns_pool.test"
	env.Run(t, resource.TestCase{
		Steps: []resource.TestStep{
			{
				Config: env.Config(poolConfig(domain, poolTwoEndpoints)),
				Check: func(s *terraform.State) error {
					env.Fake.SetPoolEndpointHealth(poolID(s), "203.0.113.10", false)
					return nil
				},
			},
			{
				Config: env.Config(poolConfig(domain, poolTwoEndpoints)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "status", "failover"),
					resource.TestCheckResourceAttr(res, "published.0", "203.0.113.20"),
					func(s *terraform.State) error {
						env.Fake.DeletePoolOutOfBand(poolID(s))
						return nil
					},
				),
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

// delete_record decides what destroy leaves in the zone.
func TestDNSPoolDeleteRecord(t *testing.T) {
	env := acctest.New(t)
	env.RequireFake(t)
	for _, keep := range []bool{false, true} {
		t.Run(fmt.Sprintf("keep=%t", keep), func(t *testing.T) {
			domain := acctest.TestDomain(t)
			var zoneID string
			env.Run(t, resource.TestCase{
				Steps: []resource.TestStep{
					{
						Config: env.Config(poolConfig(domain, fmt.Sprintf("  delete_record = %t\n", !keep)+poolTwoEndpoints)),
						Check: func(s *terraform.State) error {
							zoneID = s.RootModule().Resources["noderings_dns_zone.test"].Primary.ID
							return nil
						},
					},
					{
						Config: env.Config(zoneConfig(domain, "")),
						Check: func(*terraform.State) error {
							left := env.Fake.PoolRecord(zoneID, "app", "A")
							if keep && (len(left) != 1 || left[0] != "203.0.113.10") {
								return fmt.Errorf("the record should stay with its current address, got %v", left)
							}
							if !keep && len(left) != 0 {
								return fmt.Errorf("the record should be gone, got %v", left)
							}
							return nil
						},
					},
				},
			})
		})
	}
}
