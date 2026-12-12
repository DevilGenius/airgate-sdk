package execution

import (
	"testing"

	"github.com/DevilGenius/airgate-sdk/metering"
	"github.com/DevilGenius/airgate-sdk/protocol"
)

func TestEndpointAliasesAreProviderDeclared(t *testing.T) {
	rule := BaseURLRule{Default: "wss://provider.test/api/responses", OptionalSuffix: "/responses"}
	if err := rule.validate(); err != nil {
		t.Fatal(err)
	}
	if rule.Key("") != rule.Key("wss://provider.test/api/") || rule.Key("") == rule.Key("https://provider.test/api/responses") || rule.Key("") == rule.Key("wss://provider.test/other/responses") {
		t.Fatal("misclassified endpoint aliases")
	}
	if (BaseURLRule{}).Key("https://relay.test/v1") != "https://relay.test/v1" {
		t.Fatal("inferred a provider-specific suffix")
	}
	for _, bad := range []BaseURLRule{
		{Default: "https://provider.test/?q=value"},
		{Default: "https://user@provider.test/"},
		{Default: rule.Default, OptionalSuffix: "responses"},
	} {
		if bad.validate() == nil {
			t.Fatalf("invalid rule accepted: %+v", bad)
		}
	}
}

func TestDescriptionUsesExactInterfaces(t *testing.T) {
	d := Description{ContractVersion: ContractVersion, MeterSchemes: []metering.Scheme{{ID: "tokens", Version: 1, Dimensions: []string{"input"}}}, Templates: []Template{{ID: "api", AccountType: "key", Interfaces: []Endpoint{
		{Interface: protocol.Interface{Protocol: "a", Operation: "generate", Transport: "http"}, MeterScheme: "tokens", MeterVersion: 1},
		{Interface: protocol.Interface{Protocol: "b", Operation: "generate", Transport: "websocket"}, MeterScheme: "tokens", MeterVersion: 1},
	}}}}
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	d.Templates[0].Interfaces = append(d.Templates[0].Interfaces, d.Templates[0].Interfaces[0])
	if err := d.Validate(); err == nil {
		t.Fatal("duplicate interface accepted")
	}
	d.Templates[0].Interfaces = d.Templates[0].Interfaces[:2]
	d.ContractVersion = ContractVersion + 1
	if err := d.Validate(); err == nil {
		t.Fatal("unsupported contract accepted")
	}
}
