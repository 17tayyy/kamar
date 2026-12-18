package main

import (
	"context"
	"io"

	"github.com/17tayyy/kamar/internal/account"
)

// chatAccounts keeps the conversations of this computer to the Claude account own names, or the one kamar's Settings
// do, telling kamar's server of it with tell.
func chatAccounts(claude, data string, own func() string, tell func(context.Context, account.Report) error, say func(string)) *account.Keeper {
	if claude == "" {
		claude = claudeCommand()
	}
	return &account.Keeper{Bin: claude, Data: data, Own: own, Tell: tell, Say: say,
		SignedIn: func(ctx context.Context, dir string) {
			if err := installPlugin(ctx, io.Discard, dir); err != nil {
				say("the account of the conversations has no plugin of kamar's: " + err.Error())
			}
		}}
}
