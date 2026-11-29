package provider

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func bundleIDLookupConfig(identifier string) string {
	return testProviderConfig + `
data "appstoreconnect_bundle_id" "test" {
  identifier = "` + identifier + `"
}
`
}

func TestAccBundleIDDataSource(t *testing.T) {
	fake := setupFake(t)
	fake.addBundleID(bundleIDAttributes{Name: "Pro", Platform: "IOS", Identifier: "com.example.app.pro"})
	fake.addBundleID(bundleIDAttributes{Name: "Share", Platform: "IOS", Identifier: "com.example.app.share"})
	fake.addBundleID(bundleIDAttributes{Name: "Short", Platform: "IOS", Identifier: "com.example.ap"})
	id := fake.addBundleID(bundleIDAttributes{Name: "Example", Platform: "MAC_OS", Identifier: "com.example.app", SeedID: "SEED000001"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: bundleIDLookupConfig("com.example.app"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.appstoreconnect_bundle_id.test", "id", id),
					resource.TestCheckResourceAttr("data.appstoreconnect_bundle_id.test", "identifier", "com.example.app"),
					resource.TestCheckResourceAttr("data.appstoreconnect_bundle_id.test", "name", "Example"),
					resource.TestCheckResourceAttr("data.appstoreconnect_bundle_id.test", "platform", "MAC_OS"),
					resource.TestCheckResourceAttr("data.appstoreconnect_bundle_id.test", "seed_id", "SEED000001"),
				),
			},
		},
	})
}

func TestAccBundleIDDataSource_NotFound(t *testing.T) {
	fake := setupFake(t)
	fake.addBundleID(bundleIDAttributes{Name: "Pro", Platform: "IOS", Identifier: "com.example.app.pro"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      bundleIDLookupConfig("com.example.app"),
				ExpectError: regexp.MustCompile(`Bundle ID Not Found`),
			},
		},
	})
}

func TestAccBundleIDDataSource_MultipleMatches(t *testing.T) {
	fake := setupFake(t)
	fake.addBundleID(bundleIDAttributes{Name: "Example", Platform: "IOS", Identifier: "com.example.app"})
	fake.addBundleID(bundleIDAttributes{Name: "Example Copy", Platform: "MAC_OS", Identifier: "com.example.app"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      bundleIDLookupConfig("com.example.app"),
				ExpectError: regexp.MustCompile(`Multiple Bundle IDs Found`),
			},
		},
	})
}

func TestAccBundleIDDataSource_InvalidIdentifier(t *testing.T) {
	setupFake(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      bundleIDLookupConfig("com.example.*"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Invalid Bundle Identifier`),
			},
		},
	})
}
