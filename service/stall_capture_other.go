//go:build !linux

package service

import "errors"

func StartStallCapture(string) (func(), error) {
	return nil, errors.New("stall capture requires Linux")
}
