// salud es lo único que llevan las imágenes sin shell para sus pruebas de vida, y para arrancar con una umask.
//
//	salud http <url>                      2xx
//	salud http+unix <socket> <ruta>       2xx
//	salud socket <socket>                 acepta conexiones
//	salud tcp <host:puerto>               acepta conexiones
//	salud reciente <archivo> <segundos>   se tocó hace menos de eso
//	salud ejecutar <umask> <programa> …   cambia la umask y se reemplaza por el programa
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

const tope = 4 * time.Second

func pedir(url, socket string) error {
	t := &http.Transport{DisableKeepAlives: true}
	if socket != "" {
		t.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		}
	}
	r, err := (&http.Client{Timeout: tope, Transport: t, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Get(url)
	if err != nil {
		return err
	}
	_ = r.Body.Close()
	if r.StatusCode < 200 || r.StatusCode > 299 {
		return fmt.Errorf("contestó %d", r.StatusCode)
	}
	return nil
}

func conectar(red, dir string) error {
	c, err := net.DialTimeout(red, dir, tope)
	if err != nil {
		return err
	}
	return c.Close()
}

func reciente(archivo, segundos string) error {
	s, err := strconv.Atoi(segundos)
	if err != nil {
		return err
	}
	i, err := os.Stat(archivo)
	if err != nil {
		return err
	}
	if edad := time.Since(i.ModTime()); edad > time.Duration(s)*time.Second {
		return fmt.Errorf("sin latido hace %s", edad.Round(time.Second))
	}
	return nil
}

func correr(a []string) error {
	uso := fmt.Errorf("uso: salud http|http+unix|socket|tcp|reciente|ejecutar …")
	if len(a) < 2 {
		return uso
	}
	switch {
	case a[0] == "http" && len(a) == 2:
		return pedir(a[1], "")
	case a[0] == "http+unix" && len(a) == 3:
		return pedir("http://localhost"+a[2], a[1])
	case a[0] == "socket" && len(a) == 2:
		return conectar("unix", a[1])
	case a[0] == "tcp" && len(a) == 2:
		return conectar("tcp", a[1])
	case a[0] == "reciente" && len(a) == 3:
		return reciente(a[1], a[2])
	case a[0] == "ejecutar" && len(a) >= 3:
		m, err := strconv.ParseInt(a[1], 8, 32)
		if err != nil {
			return err
		}
		syscall.Umask(int(m))
		return syscall.Exec(a[2], a[2:], os.Environ())
	}
	return uso
}

func main() {
	if err := correr(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
