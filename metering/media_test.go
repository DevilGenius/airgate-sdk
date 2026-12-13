package metering

import (
	"encoding/json/v2"
	"testing"
)

func TestMediaItemsPreserveAttributes(t *testing.T) {
	u := Measurement{Scheme: "images", Version: 1, Complete: true, Items: []Item{
		{Dimensions: map[string]string{OutputImages: "2"}, Attributes: map[string]string{"image_size": "1024x1024", "image_quality": "high"}},
		{Dimensions: map[string]string{OutputImages: "1"}, Attributes: map[string]string{"image_size": "1024x1536", "image_quality": "standard"}},
	}}
	data, err := json.Marshal(u)
	if err != nil {
		t.Fatal(err)
	}
	var restored Measurement
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	if len(restored.Items) != 2 || restored.Items[1].Attributes["image_size"] != "1024x1536" {
		t.Fatal("media groups lost in transport")
	}
	if restored.CacheTTLSeconds != nil {
		t.Fatal("absent TTL was synthesized")
	}
}

func TestStandardUnits(t *testing.T) {
	for dimension, want := range map[string]Unit{OutputImages: Images, OutputVideos: Videos, InputAudioSeconds: Seconds, OutputVideoSeconds: Seconds, InputVideoFrames: Frames, SearchRequests: Requests, InputImageTokens: Tokens} {
		got, ok := StandardUnit(dimension)
		if !ok || got != want {
			t.Fatalf("%s: %s", dimension, got)
		}
	}
}
