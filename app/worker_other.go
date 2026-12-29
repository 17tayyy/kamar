//go:build !windows

package main

import (
	"errors"

	"github.com/17tayyy/kamar/app/keeper"
	"github.com/17tayyy/kamar/app/notice"
)

// Elsewhere than on Windows the app does not run kamar worker yet.

type nowhere struct{}

func newKeeper(func(notice.Notice)) *keeper.Keeper { return &keeper.Keeper{Host: nowhere{}} }

var errNotHere = errors.New("running tasks here is for Windows")

func (nowhere) Ready() string                   { return errNotHere.Error() }
func (nowhere) Start() (keeper.Process, error)  { return nil, errNotHere }
func (nowhere) Follow() (keeper.Process, error) { return nil, errNotHere }
func (nowhere) Hold() (keeper.Process, error)   { return nil, errNotHere }
func (nowhere) State() (keeper.Report, error)   { return keeper.Report{}, errNotHere }
func (nowhere) Drain() (keeper.Report, error)   { return keeper.Report{}, errNotHere }
func (nowhere) Terminate(bool) error            { return nil }
func workerReady() string                       { return errNotHere.Error() }
func writeWorkerConfig(string, string, string, int, bool, string, string) error {
	return errNotHere
}
func joinedAs(string) string                            { return "" }
func installKamar(string, string, string, string) error { return errNotHere }
func runKamar(string) (string, error)                   { return "", errNotHere }
