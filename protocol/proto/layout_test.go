package proto

import (
	"testing"

	"google.golang.org/protobuf/reflect/protoreflect"
)

func TestWireFieldLayout(t *testing.T) {
	var check func(protoreflect.MessageDescriptors)
	check = func(messages protoreflect.MessageDescriptors) {
		for i := 0; i < messages.Len(); i++ {
			m := messages.Get(i)
			if m.ReservedNames().Len() != 0 || m.ReservedRanges().Len() != 0 {
				t.Errorf("%s retains retired wire fields", m.FullName())
			}
			for n := 0; n < m.Fields().Len(); n++ {
				f := m.Fields().Get(n)
				if int(f.Number()) != n+1 {
					t.Errorf("%s = %d, want %d", f.FullName(), f.Number(), n+1)
				}
			}
			check(m.Messages())
		}
	}
	check(File_plugin_proto.Messages())
	check(File_execution_proto.Messages())
}
