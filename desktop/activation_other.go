//go:build !darwin

package main

func setWindowActivationPolicy(bool) {}

func activateApp() {}
