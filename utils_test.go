package main

import "testing"

func TestIsOneOf(t *testing.T) {
	tests := []struct {
		name string
		text string
		args []string
		want bool
	}{
		{name: "empty message", text: "", args: []string{"/start", "/help"}, want: false},
		{name: "empty message without args", text: "", want: false},
		{name: "regular text", text: "hello", args: []string{"/start"}, want: false},
		{name: "matching slash command", text: "/start", args: []string{"/start"}, want: true},
		{name: "matching command without slash", text: "/start", args: []string{"start"}, want: true},
		{name: "case insensitive", text: "/HELP", args: []string{"/help"}, want: true},
		{name: "command with bot mention", text: "/start@my_bot", args: []string{"/start"}, want: true},
		{name: "nonmatching command", text: "/settings", args: []string{"/start", "/help"}, want: false},
		{name: "prefix command", text: "/starter", args: []string{"/start"}, want: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isOneOf(tc.text, tc.args...); got != tc.want {
				t.Errorf("isOneOf(%q, %q...) = %t, want %t", tc.text, tc.args, got, tc.want)
			}
		})
	}
}
