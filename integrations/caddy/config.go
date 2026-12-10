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
	return RouteUpstreamWithCertificate(host, upstream, tls, "", "")
}

func RouteUpstreamWithCertificate(host, upstream string, tls bool, certFile, keyFile string) (string, error) {
	validHost := hostname.MatchString(host) && strings.Contains(host, ".")
	if strings.HasPrefix(host, "*.") {
		validHost = hostname.MatchString(strings.TrimPrefix(host, "*.")) && strings.Contains(host, ".")
	}
	if !validHost {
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
	config := fmt.Sprintf("%s {\n", host)
	if certFile != "" || keyFile != "" {
		if certFile == "" || keyFile == "" {
			return "", fmt.Errorf("certificate and key are both required")
		}
		config += fmt.Sprintf("\ttls %s %s\n", certFile, keyFile)
	}
	// Some guest applications (notably Jellyfin) reject the public hostname
	// when it is forwarded as Host. Keep the public hostname for Caddy/TLS,
	// but send a local upstream Host header to the guest.
	config += fmt.Sprintf("\treverse_proxy %s://%s {\n\t\theader_up Host 127.0.0.1\n\t}\n}\n", scheme, upstream)
	return config, nil
}
