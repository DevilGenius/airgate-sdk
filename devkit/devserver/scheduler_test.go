package devserver

import (
	"strconv"
	"testing"

	"github.com/DevilGenius/airgate-sdk/execution"
)

func TestSchedulerCooldownClearedBySuccess(t *testing.T) {
	for _, kind := range []string{"oauth", "apikey"} {
		t.Run(kind, func(t *testing.T) {
			store := storeWithAccounts(t, DevAccount{Name: kind, AccountType: kind})
			a := store.First()
			key := strconv.FormatInt(a.ID, 10)
			s := NewScheduler(store, ScheduleWeightedRR)
			s.ReportResult(a.ID, execution.Result{Status: execution.Failed, Evidence: execution.Rejected, Failure: &execution.Failure{Class: execution.Authentication, HTTPStatus: 403}})
			if s.Status()["cooldowns"].(map[string]string)[key] == "" {
				t.Fatal("missing cooldown")
			}
			s.ReportResult(a.ID, execution.Result{Status: execution.Completed, Evidence: execution.Executed})
			if s.Status()["cooldowns"].(map[string]string)[key] != "" {
				t.Fatal("success did not clear cooldown")
			}
		})
	}
}
