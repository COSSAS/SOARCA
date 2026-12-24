package secrets

import (
	"fmt"
	"slices"
	"time"

	"soarca/pkg/models/resources/secrets"

	"github.com/openbao/openbao/api/v2"
)

// requirement is one OpenBao capability on one endpoint of the mount.
type requirement struct {
	endpoint   string
	capability string
}

// The kind and description live in each version's data, so listing and
// reading metadata also need read on data. Every write returns metadata, so
// it needs read on metadata too.
var (
	readData     = requirement{"data", "read"}
	readMetadata = requirement{"metadata", "read"}
	required     = map[secrets.Operation][]requirement{
		secrets.OperationList:            {{"detailed-metadata", "list"}, readData},
		secrets.OperationGet:             {readMetadata, readData},
		secrets.OperationRead:            {readData},
		secrets.OperationCreate:          {{"data", "create"}, readMetadata},
		secrets.OperationUpdate:          {{"data", "update"}, readMetadata},
		secrets.OperationDeleteVersion:   {{"delete", "update"}, readMetadata},
		secrets.OperationUndeleteVersion: {{"undelete", "update"}, readMetadata},
		secrets.OperationDestroyVersion:  {{"destroy", "update"}, readMetadata},
		secrets.OperationDelete:          {{"metadata", "delete"}, readMetadata},
	}
	endpoints = []string{"data", "metadata", "detailed-metadata", "delete", "undelete", "destroy"}
)

// run logs in, keeps the token alive while it can be renewed, and logs in
// again when it cannot. It never returns.
func (database *OpenBaoSecretsDatabase) run() {
	for {
		token, err := database.client.Auth().Login(background, database.auth)
		if err == nil {
			err = database.refresh()
		}
		if err != nil {
			database.setUnavailable(fmt.Errorf("%w: %v", secrets.ErrUnavailable, err))
			log.Warning("OpenBao login failed, retrying in ", retryDelay, ": ", err)
			time.Sleep(retryDelay)
			continue
		}
		log.Info("logged in to OpenBao")

		started := time.Now()
		database.keepAlive(token)
		if time.Since(started) < time.Second {
			time.Sleep(retryDelay) // a token the watcher cannot keep alive at all
		}
	}
}

// keepAlive renews the token and returns when it can no longer be renewed.
func (database *OpenBaoSecretsDatabase) keepAlive(token *api.Secret) {
	watcher, err := database.client.NewLifetimeWatcher(&api.LifetimeWatcherInput{Secret: token})
	if err != nil {
		log.Warning("cannot renew the OpenBao token: ", err)
		return
	}
	go watcher.Start()
	defer watcher.Stop()
	for {
		select {
		case err := <-watcher.DoneCh():
			if err != nil {
				log.Warning("OpenBao token renewal stopped: ", err)
			}
			return
		case <-watcher.RenewCh():
			log.Debug("renewed the OpenBao token")
		}
	}
}

// refresh asks OpenBao what the current token may do.
func (database *OpenBaoSecretsDatabase) refresh() error {
	granted := make(map[string][]string, len(endpoints))
	for _, endpoint := range endpoints {
		capabilities, err := database.client.Sys().CapabilitiesSelf(database.probePath(endpoint))
		if err != nil {
			return err
		}
		granted[endpoint] = capabilities
	}

	database.mutex.Lock()
	defer database.mutex.Unlock()
	database.capabilities = capabilitiesFrom(granted)
	database.unavailable = nil
	return nil
}

func (database *OpenBaoSecretsDatabase) setUnavailable(err error) {
	database.mutex.Lock()
	defer database.mutex.Unlock()
	database.unavailable = err
}

// probePath is a concrete path under the prefix: OpenBao answers capability
// questions for paths, not for patterns.
func (database *OpenBaoSecretsDatabase) probePath(endpoint string) string {
	if endpoint == "detailed-metadata" {
		return database.mount + "/detailed-metadata/" + database.prefix + "/"
	}
	return database.mount + "/" + endpoint + "/" + database.prefix + "/capability-probe"
}

func capabilitiesFrom(granted map[string][]string) secrets.Capabilities {
	result := secrets.Capabilities{Backend: "openbao", Production: true, Operations: []secrets.Operation{}}
	for _, operation := range secrets.AllOperations {
		allowed := true
		for _, need := range required[operation] {
			have := granted[need.endpoint]
			if !slices.Contains(have, need.capability) && !slices.Contains(have, "root") {
				allowed = false
			}
		}
		if allowed {
			result.Operations = append(result.Operations, operation)
		}
	}
	return result
}
