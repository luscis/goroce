// Package cli shares controller access and private downloads across CLI commands.
package cli

import (
	"bytes"
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/luscis/goroce/internal/tokenfile"
)

type Local struct {
	Port      int
	TokenFile string
}

// LocalFlags keeps local commands independent of remote API credentials.
func LocalFlags(fs *flag.FlagSet) *Local {
	c := new(Local)
	fs.IntVar(&c.Port, "port", 8080, "Local controller API port")
	fs.StringVar(&c.TokenFile, "token-file", "", "Controller API token file")
	return c
}

func (c Local) Client(timeout time.Duration) (*Client, error) {
	token, err := tokenfile.Load(c.TokenFile, c.Port, false)
	if err != nil {
		return nil, err
	}
	return NewClient(fmt.Sprintf("http://127.0.0.1:%d", c.Port), "Bearer "+token, timeout), nil
}

type Client struct {
	http.Client
	origin, authorization string
}

func NewClient(origin, authorization string, timeout time.Duration) *Client {
	return &Client{
		Client: http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		origin: origin, authorization: authorization,
	}
}

func (c *Client) Request(method, path string, payload []byte) (*http.Request, error) {
	r, err := http.NewRequest(method, c.origin+"/api/v1"+path, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	r.Header.Set("Authorization", c.authorization)
	r.Header.Set("X-GoRoCE-Client", "cli")
	if payload != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	return r, nil
}

// WritePrivate reserves a new file before making a request that could issue
// credentials. Never overwrite an existing file or leave a partial download.
func WritePrivate(path string, write func(*os.File) error) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	err = write(f)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}
