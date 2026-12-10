package web

import "embed"

// ui — шаблоны и статика, вшитые в бинарник.
//
//go:embed ui/templates/*.html ui/static/*
var ui embed.FS
