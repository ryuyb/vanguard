//go:build e2e

package main

// The automation plugin drives the running app from outside, as an agent or
// an end-to-end test runner does: list its windows, read their native UI as
// elements, press, fill, click and type, and capture them.
//
// The build tag keeps it out of the app's release. Build it for tests with
//
//	go build -tags e2e -o build/vanguard-e2e .
//
// and start the app with MYGO_AUTOMATION naming the socket to listen on:
//
//	MYGO_AUTOMATION=/tmp/vanguard.sock build/vanguard-e2e
//
// Absent the variable it does nothing. See
// https://mygo.run/zh/docs/plugins/automation
import _ "github.com/egoist/mygo/plugins/automation"
