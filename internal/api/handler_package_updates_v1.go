package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// PackageCheck is the body of a check for package updates.
type PackageCheck struct {
	AgentIDs []string `json:"agent_ids"`
	// SecurityOnly leaves out every update that is not for security.
	SecurityOnly bool `json:"security_only,omitempty"`
	// Vulnerability is a known one that Packages have, by the names of
	// /vulnerabilities. Unless security_only is set, only these packages are
	// updated and what they need, and none is removed. The result says for each
	// host whether that repairs it.
	Vulnerability string   `json:"vulnerability,omitempty" example:"CVE-2026-1234"`
	Packages      []string `json:"packages,omitempty" maxItems:"20" example:"openssl"`
	// Selector is how the hosts were chosen, such as "tag:env=prod". It is
	// recorded only.
	Selector string `json:"selector,omitempty"`
}

// PackageInstall is the body of an install of package updates.
type PackageInstall struct {
	// CheckID is the bulk task of the check, which ended less than a day ago.
	CheckID string `json:"check_id" binding:"required"`
	// AgentIDs are the hosts of the check to install on. Default: all with
	// updates.
	AgentIDs []string `json:"agent_ids,omitempty"`
	// Restart restarts a host that needs it after the install.
	Restart bool `json:"restart,omitempty"`
}

// checkPackageUpdates asks hosts what an update would change.
//
// @Summary     Check for package updates
// @Description Refreshes the package lists of each host and says what an update would change;
// @Description it installs nothing. Linux hosts with apt or dnf, whose agent runs as root. The
// @Description answer is a bulk task of kind package_check: read its hosts for the packages. For a known
// @Description vulnerability a host has a code: updatable, repaired, needs_restart, needs_service_restart or
// @Description not_known; or it failed with held, blocked, needs_pro, no_repair, no_kernel_package,
// @Description unsupported or not_root. Needs hosts:exec.
// @ID          package_updates_check
// @Tags        package-updates
// @Accept      json
// @Produce     json
// @Param       pid  path string       true "Project ID"
// @Param       body body PackageCheck true "hosts and which updates"
// @Success     202 {object} operations.BulkTaskView
// @Failure     400 {object} errorJSON "invalid body, no host or more than 500"
// @Failure     403 {object} deniedJSON
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/package_updates/check [post]
func checkPackageUpdates(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body PackageCheck
		if err := c.ShouldBindJSON(&body); err != nil {
			badRequest(c, "invalid json: %v", err)
			return
		}
		res, err := ops.CheckPackages.Do(c.Request.Context(), restCaller(c), &operations.CheckPackagesRequest{
			BulkRequest: bulkTargets(c, body.AgentIDs, 0, body.Selector), SecurityOnly: body.SecurityOnly,
			Vulnerability: body.Vulnerability, Packages: body.Packages,
		})
		writeOpResult(c, http.StatusAccepted, res, err)
	}
}

// installPackageUpdates installs updates on the hosts of a check.
//
// @Summary     Install package updates
// @Description On the hosts where the check found updates: 5 at a time, and none is begun after
// @Description one failed. Each host works out again what to install, by the rule of the check, and
// @Description its result has what changed. For a known vulnerability it says in code what became of it:
// @Description repaired, needs_restart, needs_service_restart, still_there or not_known. The answer is a
// @Description bulk task of kind package_install. Needs hosts:exec.
// @ID          package_updates_install
// @Tags        package-updates
// @Accept      json
// @Produce     json
// @Param       pid  path string         true "Project ID"
// @Param       body body PackageInstall true "the check, and where"
// @Success     202 {object} operations.BulkTaskView
// @Failure     400 {object} errorJSON "invalid body, or a host without updates in the check"
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON "no such check"
// @Failure     409 {object} errorJSON "the check still runs, is older than a day, or found nothing"
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/package_updates/install [post]
func installPackageUpdates(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body PackageInstall
		if err := c.ShouldBindJSON(&body); err != nil {
			badRequest(c, "invalid json: %v", err)
			return
		}
		res, err := ops.InstallPackages.Do(c.Request.Context(), restCaller(c), &operations.InstallPackagesRequest{
			Project: c.Param("pid"), CheckID: body.CheckID, Agents: body.AgentIDs, Restart: body.Restart,
		})
		writeOpResult(c, http.StatusAccepted, res, err)
	}
}
