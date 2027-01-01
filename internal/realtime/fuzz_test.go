package realtime

import "testing"

func FuzzParseChannelsAndTopic(f *testing.F) {
	seeds := []string{
		"public:news,staff:ops",
		"member:m1",
		"public:news,public:news",
		"bad topic!,../x",
		"",
		"a:b:c:d:e",
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		topics, err := ParseChannelsParam(raw)
		if err != nil {
			return
		}
		for _, ch := range topics {
			if !ValidTopic(ch) {
				t.Fatalf("ParseChannelsParam returned invalid topic %q", ch)
			}
		}
	})
}
