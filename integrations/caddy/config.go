package caddy

import (
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
)

var hostname = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$`)

func Route(host string, upstreamIP string, upstreamPort int, tls bool) (string, error) {
	if !hostname.MatchString(host) || !strings.Contains(host, ".") {
		return "", fmt.Errorf("invalid hostname")
	}
	if net.ParseIP(upstreamIP) == nil {
		return "", fmt.Errorf("invalid upstream IP")
	}
	if upstreamPort < 1 || upstreamPort > 65535 {
		return "", fmt.Errorf("invalid upstream port")
	}
	scheme := "http"
	if tls {
		scheme = "https"
	}
	return fmt.Sprintf("%s {\n\treverse_proxy %s://%s:%s\n}\n", host, scheme, upstreamIP, strconv.Itoa(upstreamPort)), nil
}
