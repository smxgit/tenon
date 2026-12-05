// Package tenon is a web framework for HTML applications (templ, htmx,
// Tailwind) and JSON APIs, built on the standard library only.
//
// An application is wired explicitly in main: starters are plain function
// calls that read their configuration, build a component and register it in
// the lifecycle. Every handler stays an [net/http.Handler].
//
// The lifecycle engine lives in package app, configuration in package config.
// This package composes them into an App and runs it.
package tenon
