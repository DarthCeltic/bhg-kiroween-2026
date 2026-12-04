//go:build !windows

package main

import "errors"

func runProductServiceCommand(arguments []string) error {
	if len(arguments) != 0 {
		return errors.New("bhg service does not accept command-line arguments")
	}
	return errors.New("the BHG protected service is available only in the packaged Windows runtime")
}
