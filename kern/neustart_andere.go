//go:build !linux

package main

const kannNeuStarten = false

func starteNeu() error { return errNeustart }
