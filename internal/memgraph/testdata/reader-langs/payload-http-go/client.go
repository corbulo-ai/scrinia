package pay

import (
	"bytes"
	"encoding/json"
	"net/http"
)

// Item is what a client sends and the server decodes.
type Item struct {
	Name string
}

// Send posts an item: its JSON is the request's body.
func Send(base string) error {
	b, err := json.Marshal(Item{Name: "widget"})
	if err != nil {
		return err
	}
	resp, err := http.Post(base+"/items", "application/json", bytes.NewReader(b))
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

// Replace puts raw bytes through a request it makes: NewRequest's body is the body Do sends.
func Replace(c *http.Client, base string) error {
	req, err := http.NewRequest("PUT", base+"/items", bytes.NewReader([]byte("raw")))
	if err != nil {
		return err
	}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

// Fetch sends no body: its match row has no payload.
func Fetch(base string) error {
	resp, err := http.Get(base + "/items")
	if err != nil {
		return err
	}
	return resp.Body.Close()
}
