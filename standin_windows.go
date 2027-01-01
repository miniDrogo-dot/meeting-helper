//go:build standin

package main

import "os"

func init() { loopStandIn = os.Getenv("MH_LOOP") }
