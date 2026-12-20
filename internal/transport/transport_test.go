package transport

import (
	"bufio"
	"context"
	"io"
	"net"
	"reflect"
	"strings"
	"testing"
)

func TestExpand(t *testing.T) {
	got := Expand("GET / HTTP/1.1[crlf]Host: [host][crlf][split]X [host_port]", "a.test:80")
	want := []string{"GET / HTTP/1.1\r\nHost: a.test\r\n", "X a.test:80"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%q", got)
	}
}

func serve(t *testing.T, reply string) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		br := bufio.NewReader(c)
		for {
			line, err := br.ReadString('\n')
			if err != nil || line == "\r\n" {
				break
			}
		}
		io.WriteString(c, reply)
	}()
	return l.Addr().String()
}

func TestDialSkipsHTTPReplies(t *testing.T) {
	p := serve(t, "HTTP/1.1 301 Moved\r\n\r\nHTTP/1.1 101 Switching\r\n\r\nSSH-2.0-uji\r\n")
	c, err := Dial(context.Background(), "a.test:80", p, "GET / HTTP/1.1[crlf][crlf]", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	b, _ := io.ReadAll(c)
	if string(b) != "SSH-2.0-uji\r\n" {
		t.Fatalf("%q", b)
	}
}

func TestDialReportsStatus(t *testing.T) {
	p := serve(t, "HTTP/1.1 403 Forbidden\r\n\r\n")
	_, err := Dial(context.Background(), "a.test:80", p, "GET / HTTP/1.1[crlf][crlf]", nil)
	if err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("%v", err)
	}
}

func TestDialErrorSebutAlamat(t *testing.T) {
	p := serve(t, "HTTP/1.1 302 Found\r\n\r\n")
	_, err := Dial(context.Background(), "a.test:80", p, "GET / HTTP/1.1[crlf][crlf]", nil)
	if err == nil || !strings.Contains(err.Error(), "302") || !strings.Contains(err.Error(), "[ke "+p+"]") {
		t.Fatalf("pesan harus memuat status dan alamat %s: %v", p, err)
	}
}
