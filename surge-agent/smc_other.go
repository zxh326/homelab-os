//go:build !darwin || !cgo

package main

type SMCSensors struct {
	Available bool
	TempC     float64
	PowerW    float64
	FanRpm    int
	FanMinRpm int
	FanMaxRpm int
}

func readMacSMCSensors() SMCSensors {
	return SMCSensors{}
}
