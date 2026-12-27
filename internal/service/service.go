//go:build !windows

// Package service sets up, starts and removes Blackbox's services.
package service

type Status string

const (
	Missing Status = "missing"
	Stopped Status = "stopped"
	Running Status = "running"
)
