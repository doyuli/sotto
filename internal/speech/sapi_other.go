//go:build !windows && !darwin

package speech

func runThread(fn func())        { fn() }
func newEngine() (engine, error) { return nil, ErrUnavailable }
func Voices() ([]Voice, error)   { return nil, ErrUnavailable }
