// Package fetch loads adidas pages through a Chrome tab.
package fetch

import (
	"errors"
	"fmt"
	"time"
)

// ErrBlocked means the site showed the block page.
var ErrBlocked = errors.New("blocked by site")

const apiDelay = 300 * time.Millisecond

// Client loads pages with a wait before each request.
// Pages are kept in memory only; nothing is saved to disk.
type Client struct {
	browser *Browser
	delay   time.Duration
}

// New makes a Client. delay is the wait before each page load.
func New(browser *Browser, delay time.Duration) *Client {
	return &Client{browser: browser, delay: delay}
}

// Get returns the body for url after the page delay.
func (c *Client) Get(url string) ([]byte, error) {
	return c.load(url, c.delay)
}

// GetAPI returns an API response after a short wait.
func (c *Client) GetAPI(url string) ([]byte, error) {
	return c.load(url, apiDelay)
}

func (c *Client) load(url string, wait time.Duration) ([]byte, error) {
	if wait > 0 {
		time.Sleep(wait)
	}
	body, _, err := c.browser.Load(url)
	if errors.Is(err, ErrBlocked) {
		return nil, fmt.Errorf("%w: %s", ErrBlocked, url)
	}
	return body, err
}
