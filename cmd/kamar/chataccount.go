package main

import (
	"context"
	"io"
	"time"

	"github.com/17tayyy/kamar/internal/account"
)

// chatAccounts keeps the conversations of this computer to the Claude account own names, or the one kamar's Settings
// do, telling kamar's server of it with tell, which gives the folders of the accounts whose plan is not to be read.
func chatAccounts(claude, data string, own func() string, tell func(context.Context, account.Report) ([]string, error), say func(string)) *account.Keeper {
	if claude == "" {
		claude = claudeCommand()
	}
	k := &account.Keeper{Bin: claude, Data: data, Own: own, Say: say,
		SignedIn: func(ctx context.Context, dir string) {
			if err := installPlugin(ctx, io.Discard, dir); err != nil {
				say("the account of the conversations has no plugin of kamar's: " + err.Error())
			}
		}}
	k.Tell = func(ctx context.Context, r account.Report) error {
		stopped, err := tell(ctx, r)
		if err == nil {
			k.StopReading(stopped)
		}
		return err
	}
	return k
}

// keepTasksAccount has the tasks of kamar's server run with the account its Settings name for them, as they change and
// as the account with the most room does, until ctx ends.
func keepTasksAccount(ctx context.Context, accounts *account.Keeper, folder func() *string) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(10 * time.Second):
		}
		accounts.SettleTasks(folder())
	}
}
