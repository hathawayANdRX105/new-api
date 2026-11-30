package handler

import "testing"

func TestDecodeAliasPath(t *testing.T) {
	cases := map[string]string{
		"DeepSeek-R1":                      "DeepSeek-R1",
		"%5B%E5%A5%97%E9%A4%90%5Dgemini-4": "[套餐]gemini-4",
		"a+b":                              "a+b",
		"%zz":                              "%zz",
	}
	for raw, want := range cases {
		if got := decodeAliasPath(raw); got != want {
			t.Fatalf("decodeAliasPath(%q) = %q, want %q", raw, got, want)
		}
	}
}
