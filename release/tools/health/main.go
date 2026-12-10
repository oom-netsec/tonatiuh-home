// health is all the shell-less images carry for their health checks, and to start with a umask.
//
//	health http <url>                      2xx
//	health http+unix <socket> <path>       2xx
//	health socket <socket>                 accepts connections
//	health tcp <host:port>                 accepts connections
//	health recent <file> <seconds>         touched less than that ago
//	health run <umask> <program> …         sets the umask and replaces itself with the program
package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"syscall"
	"time"
)

const timeout = 4 * time.Second

func fetchURL(url, socket string) error {
	t := &http.Transport{DisableKeepAlives: true}
	if socket != "" {
		t.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		}
	}
	r, err := (&http.Client{Timeout: timeout, Transport: t, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Get(url)
	if err != nil {
		return err
	}
	_ = r.Body.Close()
	if r.StatusCode < 200 || r.StatusCode > 299 {
		return fmt.Errorf("answered %d", r.StatusCode)
	}
	return nil
}

func dial(network, address string) error {
	c, err := net.DialTimeout(network, address, timeout)
	if err != nil {
		return err
	}
	return c.Close()
}

func recent(file, seconds string) error {
	s, err := strconv.Atoi(seconds)
	if err != nil {
		return err
	}
	i, err := os.Stat(file)
	if err != nil {
		return err
	}
	if age := time.Since(i.ModTime()); age > time.Duration(s)*time.Second {
		return fmt.Errorf("no heartbeat for %s", age.Round(time.Second))
	}
	return nil
}

func run(a []string) error {
	usage := fmt.Errorf("usage: health http|http+unix|socket|tcp|recent|run …")
	if len(a) < 2 {
		return usage
	}
	switch {
	case a[0] == "http" && len(a) == 2:
		return fetchURL(a[1], "")
	case a[0] == "http+unix" && len(a) == 3:
		return fetchURL("http://localhost"+a[2], a[1])
	case a[0] == "socket" && len(a) == 2:
		return dial("unix", a[1])
	case a[0] == "tcp" && len(a) == 2:
		return dial("tcp", a[1])
	case a[0] == "recent" && len(a) == 3:
		return recent(a[1], a[2])
	case a[0] == "run" && len(a) >= 3:
		m, err := strconv.ParseInt(a[1], 8, 32)
		if err != nil {
			return err
		}
		syscall.Umask(int(m))
		return syscall.Exec(a[2], a[2:], os.Environ())
	}
	return usage
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
