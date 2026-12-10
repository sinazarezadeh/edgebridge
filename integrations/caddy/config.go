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
	return RouteUpstream(host, net.JoinHostPort(upstreamIP, strconv.Itoa(upstreamPort)), tls)
}

func RouteUpstream(host, upstream string, tls bool) (string, error) {
	if !hostname.MatchString(host) || !strings.Contains(host, ".") {
		return "", fmt.Errorf("invalid hostname")
	}
	upstreamHost, upstreamPort, err := net.SplitHostPort(upstream)
	if err != nil || net.ParseIP(upstreamHost) == nil {
		return "", fmt.Errorf("invalid upstream port")
	}
	port, err := strconv.Atoi(upstreamPort)
	if err != nil || port < 1 || port > 65535 {
		return "", fmt.Errorf("invalid upstream port")
	}
	scheme := "http"
	if tls {
		scheme = "https"
	}
	return fmt.Sprintf("%s {\n\treverse_proxy %s://%s\n}\n", host, scheme, upstream), nil
}
