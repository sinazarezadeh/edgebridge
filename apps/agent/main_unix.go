//go:build !windows

package main

import "log"

func main() {
	runAgent()
	log.Print("EdgeBridge Agent stopped")
}
