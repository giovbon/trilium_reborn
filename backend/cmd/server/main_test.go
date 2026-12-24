package main

import "testing"

func TestIsLoopbackListenAddress(t *testing.T) {
	cases := []struct {
		address string
		want    bool
	}{
		{address: "127.0.0.1:8080", want: true},
		{address: "localhost:8080", want: true},
		{address: "[::1]:8080", want: true},
		{address: "0.0.0.0:8080", want: false},
		{address: ":8080", want: false},
		{address: "192.168.1.20:8080", want: false},
		{address: "not-an-address", want: false},
	}
	for _, test := range cases {
		if got := isLoopbackListenAddress(test.address); got != test.want {
			t.Errorf("isLoopbackListenAddress(%q) = %v, want %v", test.address, got, test.want)
		}
	}
}
