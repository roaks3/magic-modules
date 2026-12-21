package gkebackup

import (
	"fmt"
	"log"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-provider-google/google/envvar"
	"github.com/hashicorp/terraform-provider-google/google/services/container"
	transport_tpg "github.com/hashicorp/terraform-provider-google/google/transport"
)

const (
	SharedGKEBackupPlanPrefix = "tf-bootstrap-gke-backup-plan-"
	SharedGKEBackupPrefix     = "tf-bootstrap-gke-backup-"
)

var sharedGKEBackupMu sync.Mutex

// BootstrapSharedGKEBackupPlan returns the name of a shared BackupPlan for the
// shared GKE cluster from container.BootstrapSharedGKECluster, creating the
// plan if it doesn't exist yet. The plan has no retention policy, so its
// backups have no delete lock.
func BootstrapSharedGKEBackupPlan(t *testing.T, testId string) string {
	project := envvar.GetTestProjectFromEnv()
	planId := SharedGKEBackupPlanPrefix + testId
	parent := fmt.Sprintf("projects/%s/locations/us-east1", project)
	planName := fmt.Sprintf("%s/backupPlans/%s", parent, planId)
	if os.Getenv("VCR_PATH") != "" && os.Getenv("VCR_MODE") == "REPLAYING" {
		return planName
	}

	config := transport_tpg.BootstrapConfig(t)
	if config == nil {
		return ""
	}

	sharedGKEBackupMu.Lock()
	defer sharedGKEBackupMu.Unlock()

	baseUrl := transport_tpg.BaseUrl(Product, config)
	_, err := sendBootstrapRequest(config, "GET", baseUrl+planName, nil)
	if err == nil {
		return planName
	}
	if !transport_tpg.IsGoogleApiErrorWithCode(err, 404) {
		t.Fatalf("Error getting shared GKE BackupPlan %q: %s", planName, err)
	}

	log.Printf("[DEBUG] Shared GKE BackupPlan %q not found, bootstrapping", planName)
	body := map[string]interface{}{
		"cluster": container.BootstrapSharedGKECluster(t, testId),
		"backupConfig": map[string]interface{}{
			"allNamespaces": true,
		},
	}
	op, err := sendBootstrapRequest(config, "POST", fmt.Sprintf("%s%s/backupPlans?backupPlanId=%s", baseUrl, parent, planId), body)
	if err != nil {
		t.Fatalf("Error creating shared GKE BackupPlan %q: %s", planName, err)
	}
	if err := GKEBackupOperationWaitTime(config, op, project, "Creating shared GKE BackupPlan", config.UserAgent, 10*time.Minute); err != nil {
		t.Fatalf("Error waiting for shared GKE BackupPlan %q to be created: %s", planName, err)
	}
	return planName
}

// BootstrapSharedGKEBackup returns the name of a shared Backup in the
// BootstrapSharedGKEBackupPlan plan, creating it if it doesn't exist yet and
// waiting until it has SUCCEEDED. A FAILED backup is deleted and created again.
func BootstrapSharedGKEBackup(t *testing.T, testId string) string {
	planName := BootstrapSharedGKEBackupPlan(t, testId)
	backupId := SharedGKEBackupPrefix + testId
	backupName := fmt.Sprintf("%s/backups/%s", planName, backupId)
	if os.Getenv("VCR_PATH") != "" && os.Getenv("VCR_MODE") == "REPLAYING" {
		return backupName
	}

	config := transport_tpg.BootstrapConfig(t)
	if config == nil {
		return ""
	}
	project := envvar.GetTestProjectFromEnv()

	sharedGKEBackupMu.Lock()
	defer sharedGKEBackupMu.Unlock()

	baseUrl := transport_tpg.BaseUrl(Product, config)
	for deadline := time.Now().Add(30 * time.Minute); time.Now().Before(deadline); time.Sleep(10 * time.Second) {
		backup, err := sendBootstrapRequest(config, "GET", baseUrl+backupName, nil)
		switch {
		case transport_tpg.IsGoogleApiErrorWithCode(err, 404):
			log.Printf("[DEBUG] Shared GKE Backup %q not found, bootstrapping", backupName)
			op, err := sendBootstrapRequest(config, "POST", fmt.Sprintf("%s%s/backups?backupId=%s", baseUrl, planName, backupId), map[string]interface{}{})
			if err != nil {
				t.Fatalf("Error creating shared GKE Backup %q: %s", backupName, err)
			}
			if err := GKEBackupOperationWaitTime(config, op, project, "Creating shared GKE Backup", config.UserAgent, 10*time.Minute); err != nil {
				t.Fatalf("Error waiting for shared GKE Backup %q to be created: %s", backupName, err)
			}
		case err != nil:
			t.Fatalf("Error getting shared GKE Backup %q: %s", backupName, err)
		case backup["state"] == "SUCCEEDED":
			return backupName
		case backup["state"] == "FAILED":
			log.Printf("[DEBUG] Shared GKE Backup %q failed (%v), deleting it", backupName, backup["stateReason"])
			op, err := sendBootstrapRequest(config, "DELETE", baseUrl+backupName+"?force=true", nil)
			if err != nil {
				t.Fatalf("Error deleting failed shared GKE Backup %q: %s", backupName, err)
			}
			if err := GKEBackupOperationWaitTime(config, op, project, "Deleting failed shared GKE Backup", config.UserAgent, 10*time.Minute); err != nil {
				t.Fatalf("Error waiting for failed shared GKE Backup %q to be deleted: %s", backupName, err)
			}
		default:
			log.Printf("[DEBUG] Waiting for shared GKE Backup %q to finish (state %v)", backupName, backup["state"])
		}
	}
	t.Fatalf("Timed out waiting for shared GKE Backup %q to succeed", backupName)
	return ""
}

func sendBootstrapRequest(config *transport_tpg.Config, method, url string, body map[string]interface{}) (map[string]interface{}, error) {
	return transport_tpg.SendRequest(transport_tpg.SendRequestOptions{
		Config:    config,
		Method:    method,
		Project:   envvar.GetTestProjectFromEnv(),
		RawURL:    url,
		UserAgent: config.UserAgent,
		Body:      body,
	})
}
