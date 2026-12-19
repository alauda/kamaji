// Copyright 2022 Clastix Labs
// SPDX-License-Identifier: Apache-2.0

package manager

import (
	"context"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
)

func TestWithShutdownDrain(t *testing.T) {
	const drain = 300 * time.Millisecond

	parent, stop := context.WithCancel(context.Background())
	ctx := withShutdownDrain(parent, drain)

	select {
	case <-ctx.Done():
		t.Fatal("context is done before the parent is")
	case <-time.After(50 * time.Millisecond):
	}

	stop()

	select {
	case <-ctx.Done():
		t.Fatal("context is done before the drain period has elapsed")
	case <-time.After(100 * time.Millisecond):
	}

	select {
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("context is not done after the drain period")
	}
}

func TestLeaderElectionTimingOptions(t *testing.T) {
	testCases := []struct {
		name         string
		args         []string
		wantDuration time.Duration
		wantRenew    time.Duration
		wantRetry    time.Duration
	}{
		{
			name:         "defaults",
			wantDuration: 60 * time.Second,
			wantRenew:    40 * time.Second,
			wantRetry:    15 * time.Second,
		},
		{
			name: "configured",
			args: []string{
				"--leader-elect-lease-duration=90s",
				"--leader-elect-renew-deadline=50s",
				"--leader-elect-retry-period=10s",
			},
			wantDuration: 90 * time.Second,
			wantRenew:    50 * time.Second,
			wantRetry:    10 * time.Second,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			flags := NewCmd(runtime.NewScheme()).Flags()
			if err := flags.Parse(tc.args); err != nil {
				t.Fatal(err)
			}

			leaseDuration, err := flags.GetDuration("leader-elect-lease-duration")
			if err != nil {
				t.Fatal(err)
			}
			renewDeadline, err := flags.GetDuration("leader-elect-renew-deadline")
			if err != nil {
				t.Fatal(err)
			}
			retryPeriod, err := flags.GetDuration("leader-elect-retry-period")
			if err != nil {
				t.Fatal(err)
			}

			opts := ctrl.Options{}
			setLeaderElectionTimings(&opts, leaseDuration, renewDeadline, retryPeriod)
			if opts.LeaseDuration == nil || *opts.LeaseDuration != tc.wantDuration {
				t.Fatalf("LeaseDuration = %v, want %s", opts.LeaseDuration, tc.wantDuration)
			}
			if opts.RenewDeadline == nil || *opts.RenewDeadline != tc.wantRenew {
				t.Fatalf("RenewDeadline = %v, want %s", opts.RenewDeadline, tc.wantRenew)
			}
			if opts.RetryPeriod == nil || *opts.RetryPeriod != tc.wantRetry {
				t.Fatalf("RetryPeriod = %v, want %s", opts.RetryPeriod, tc.wantRetry)
			}
		})
	}
}
