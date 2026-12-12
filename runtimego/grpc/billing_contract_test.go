package grpc

import (
	"reflect"
	"testing"

	pb "github.com/DevilGenius/airgate-sdk/protocol/proto"
	sdk "github.com/DevilGenius/airgate-sdk/sdkgo"
)

func TestNoPluginBillingInstructionsOnWire(t *testing.T) {
	usage := (&pb.Usage{}).ProtoReflect().Descriptor()
	if usage.Fields().ByName("billing") != nil {
		t.Fatal("plugin billing instructions reintroduced on wire")
	}
	if _, ok := reflect.TypeFor[sdk.Usage]().FieldByName("Billing"); ok {
		t.Fatal("plugin billing instructions reintroduced")
	}
}
