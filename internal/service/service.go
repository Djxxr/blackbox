//go:build !windows

// Package service zakłada, uruchamia i usuwa usługi Blackboxa.
package service

type Status string

const (
	Missing Status = "missing"
	Stopped Status = "stopped"
	Running Status = "running"
)
