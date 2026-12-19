//go:build linux

package redirect

import "testing"

func TestQinfo(t *testing.T) {
	q := append(make([]byte, 12), 3, 'w', 'w', 'w', 6, 'g', 'o', 'o', 'g', 'l', 'e', 3, 'c', 'o', 'm', 0, 0, 28, 0, 1)
	if got := qinfo(q); got != "AAAA www.google.com" {
		t.Fatal(got)
	}
	if qinfo([]byte{1, 2}) != "?" {
		t.Fatal("pendek harus ?")
	}
}
