package netmon

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
)

// Internet describes the line as the outside world sees it.
type Internet struct {
	IP      string // public IP address
	ISP     string // provider name
	City    string
	Country string
}

// LookupURL answers with the caller's public IP and provider.
const LookupURL = "https://ipinfo.io/json"

var asNumber = regexp.MustCompile(`^AS\d+\s+`)

// LookupInternet asks url which public IP and provider this connection uses.
func LookupInternet(ctx context.Context, client *http.Client, url string) (Internet, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Internet{}, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return Internet{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Internet{}, fmt.Errorf("lookup replied %s", resp.Status)
	}
	var v struct {
		IP      string `json:"ip"`
		Org     string `json:"org"`
		City    string `json:"city"`
		Country string `json:"country"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&v); err != nil {
		return Internet{}, err
	}
	if net.ParseIP(v.IP) == nil {
		return Internet{}, fmt.Errorf("lookup gave no IP address")
	}
	return Internet{IP: v.IP, ISP: asNumber.ReplaceAllString(v.Org, ""), City: v.City, Country: v.Country}, nil
}
