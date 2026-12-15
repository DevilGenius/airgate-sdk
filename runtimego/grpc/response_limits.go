package grpc

import (
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	pb "github.com/DevilGenius/airgate-sdk/protocol/proto"
	sdk "github.com/DevilGenius/airgate-sdk/sdkgo"
)

func checkMessageSize(message proto.Message) error {
	if proto.Size(message) > PluginGRPCMaxMessageBytes {
		return status.Error(codes.ResourceExhausted, "plugin message exceeds transport budget")
	}
	return nil
}

// Check the fully assembled WebSocket result frame.
// Diagnostics are optional; never reject a valid response just to retain them.
func checkOutcomeMessage(outcome *pb.ForwardOutcome, message proto.Message) error {
	if len(outcome.GetUpstream().GetBody()) > sdk.MaxBufferedResponseBytes {
		return status.Error(codes.ResourceExhausted, "plugin response body exceeds payload budget")
	}
	if checkMessageSize(message) != nil {
		outcome.FinalErrorDiagnostic = nil
	}
	return checkMessageSize(message)
}
