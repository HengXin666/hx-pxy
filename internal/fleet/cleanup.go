package fleet

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/HengXin666/hx-pxy/internal/cfworker"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// ErrSweepRunning: a maintenance pass holds the fleet; the delete is not queued.
var ErrSweepRunning = errors.New("fleet maintenance pass in progress")

// providerWorker finds the fleet worker deployed for a provider.
func (s *Service) providerWorker(ctx context.Context, providerID string) (store.FleetWorkerRecord, store.CFAccountRecord, bool, error) {
	if providerID == "" {
		return store.FleetWorkerRecord{}, store.CFAccountRecord{}, false, nil
	}
	accounts, err := s.store.ListCFAccounts(ctx)
	if err != nil {
		return store.FleetWorkerRecord{}, store.CFAccountRecord{}, false, err
	}
	for _, account := range accounts {
		workers, err := s.store.ListFleetWorkers(ctx, account.ID)
		if err != nil {
			return store.FleetWorkerRecord{}, store.CFAccountRecord{}, false, err
		}
		for _, worker := range workers {
			if worker.ProviderID == providerID {
				return worker, account, true, nil
			}
		}
	}
	return store.FleetWorkerRecord{}, store.CFAccountRecord{}, false, nil
}

// HasProviderWorker reports whether the fleet deployed the worker behind a provider.
func (s *Service) HasProviderWorker(ctx context.Context, providerID string) (bool, error) {
	_, _, found, err := s.providerWorker(ctx, providerID)
	return found, err
}

/*
死节点清理的源头删除: 删掉 fleet 部署的 CF Worker, 与判封同一套收尾
.agents/notes/implemented/feature/2027-01-02-node-dead-cleanup.md
*/
func (s *Service) DeleteProviderWorker(ctx context.Context, providerID string) (string, error) {
	if !s.sweepMu.TryLock() {
		return "", ErrSweepRunning
	}
	defer s.sweepMu.Unlock()
	worker, account, found, err := s.providerWorker(ctx, providerID)
	if err != nil {
		return "", err
	}
	if !found {
		return "", fmt.Errorf("no fleet worker for provider %s", providerID)
	}
	settings, err := s.settingsRead(ctx)
	if err != nil {
		return "", err
	}
	client := cfworker.NewClient(decryptToken(account.APITokenEncrypted, s.secretBox, account.ID), settings.Fleet.Proxy, 30*time.Second)
	if err := client.DeleteWorker(ctx, account.CFAccountID, worker.WorkerName); err != nil {
		return "", err
	}
	detail := "worker " + worker.WorkerName + " deleted"
	if err := s.disableProvider(ctx, providerID); err != nil {
		detail += "; disabling its provider failed: " + truncateStr(err.Error(), 120)
	}
	if err := s.store.DeleteFleetWorker(ctx, account.ID, worker.WorkerName); err != nil {
		detail += "; dropping the fleet record failed: " + truncateStr(err.Error(), 120)
	}
	return detail, nil
}
