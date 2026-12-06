package forgejo

import (
	"context"
	"fmt"
	"strings"
)

type Team struct {
	ID                      int64             `json:"id"`
	Name                    string            `json:"name"`
	Description             string            `json:"description"`
	Permission              string            `json:"permission"`
	Units                   []string          `json:"units"`
	UnitsMap                map[string]string `json:"units_map"`
	IncludesAllRepositories bool              `json:"includes_all_repositories"`
	CanCreateOrgRepo        bool              `json:"can_create_org_repo"`
}

func (c *Client) EnsurePublisherTeam(ctx context.Context, org, name, namespace string) (int64, error) {
	marker := fmt.Sprintf(publisherTeamMarkerFormat, namespace)
	return c.ensureManagedTeam(ctx, org, name, writePermission, marker)
}

func (c *Client) EnsureSharedReaderTeam(ctx context.Context, org, name string) (int64, error) {
	team, found, err := findOne(ctx, c, fmt.Sprintf(organizationTeamsPathFormat, escape(org)), "", func(team Team) bool {
		return strings.EqualFold(team.Name, name)
	})
	if err != nil {
		return 0, fmt.Errorf("Could not list teams in shared organization %q: %w", org, err)
	}
	marker := sharedPackageReadersMarker
	if found {
		return c.reconcileSharedReaderTeam(ctx, org, name, marker, team)
	}
	return c.createManagedTeam(ctx, org, name, readPermission, marker)
}

func (c *Client) reconcileSharedReaderTeam(ctx context.Context, org, name, marker string, team Team) (int64, error) {
	if team.Description == marker {
		return c.reconcileManagedTeam(ctx, org, name, readPermission, marker, team)
	}
	if !teamHasPackagePermission(team, readPermission) {
		return 0, fmt.Errorf("Shared team %q in organization %q must have package-only read permission; refusing to modify an existing shared team", name, org)
	}
	return team.ID, nil
}

func (c *Client) ensureManagedTeam(ctx context.Context, org, name, permission, marker string) (int64, error) {
	team, found, err := findOne(ctx, c, fmt.Sprintf(organizationTeamsPathFormat, escape(org)), "", func(team Team) bool {
		return strings.EqualFold(team.Name, name)
	})
	if err != nil {
		return 0, fmt.Errorf("Could not list teams in organization %q: %w", org, err)
	}
	if found {
		return c.reconcileManagedTeam(ctx, org, name, permission, marker, team)
	}
	return c.createManagedTeam(ctx, org, name, permission, marker)
}

func (c *Client) reconcileManagedTeam(
	ctx context.Context,
	org string,
	name string,
	permission string,
	marker string,
	team Team,
) (int64, error) {
	if team.Description != marker {
		return 0, fmt.Errorf("Forgejo team %q in organization %q is not marked as managed by this controller; refusing to adopt it", name, org)
	}
	if teamHasPackagePermission(team, permission) {
		return team.ID, nil
	}
	if err := c.updateTeam(ctx, team.ID, name, permission, marker); err != nil {
		return 0, err
	}
	return team.ID, nil
}

func (c *Client) createManagedTeam(ctx context.Context, org, name, permission, marker string) (int64, error) {
	var created Team
	err := c.post(ctx, fmt.Sprintf(organizationTeamsCollectionPathFormat, escape(org)), map[string]any{
		fieldName:                            name,
		fieldDescription:                     marker,
		fieldPermission:                      permission,
		fieldIncludesAllRepositories:         false,
		fieldCanCreateOrganizationRepository: false,
		fieldUnitsMap:                        packageOnlyUnits(permission),
	}, &created)
	if err != nil {
		if isStatus(err, 409) {
			return 0, fmt.Errorf("Forgejo team %q was concurrently created; retry reconciliation to verify its ownership marker", name)
		}
		return 0, fmt.Errorf("Could not create team %q in organization %q: %w", name, org, err)
	}
	if err := c.updateTeam(ctx, created.ID, name, permission, marker); err != nil {
		return 0, err
	}
	return created.ID, nil
}

func (c *Client) updateTeam(ctx context.Context, teamID int64, name, permission, marker string) error {
	if err := c.patch(ctx, fmt.Sprintf(teamPathFormat, teamID), map[string]any{
		fieldName:                            name,
		fieldDescription:                     marker,
		fieldPermission:                      permission,
		fieldIncludesAllRepositories:         false,
		fieldCanCreateOrganizationRepository: false,
		fieldUnitsMap:                        packageOnlyUnits(permission),
	}); err != nil {
		return fmt.Errorf("Could not enforce package-only %q permission on Forgejo team %d: %w", permission, teamID, err)
	}
	return nil
}

func teamHasPackagePermission(team Team, permission string) bool {
	if team.Permission != permission || team.IncludesAllRepositories || team.CanCreateOrgRepo {
		return false
	}
	if len(team.Units) == 1 && team.Units[0] == packageUnit {
		return packageUnitListHasPermission(team, permission)
	}
	if len(team.UnitsMap) == 0 {
		return false
	}
	return packageUnitsMapHasPermission(team.UnitsMap, permission)
}

func packageUnitListHasPermission(team Team, permission string) bool {
	for unit, access := range team.UnitsMap {
		if unit != packageUnit && access != noPermission {
			return false
		}
	}
	return team.UnitsMap[packageUnit] == "" || team.UnitsMap[packageUnit] == permission
}

func packageUnitsMapHasPermission(unitsMap map[string]string, permission string) bool {
	expected := packageOnlyUnits(permission)
	if len(unitsMap) != len(expected) {
		return false
	}
	for unit, access := range expected {
		if unitsMap[unit] != access {
			return false
		}
	}
	return true
}

func packageOnlyUnits(permission string) map[string]string {
	units := map[string]string{}
	for _, unit := range []string{
		"repo.code", "repo.issues", "repo.ext_issues", "repo.wiki", "repo.ext_wiki",
		"repo.pulls", "repo.releases", "repo.projects", packageUnit, "repo.actions",
	} {
		units[unit] = noPermission
	}
	units[packageUnit] = permission
	return units
}

func (c *Client) EnsureTeamMembership(ctx context.Context, teamID int64, username string) error {
	if err := c.put(ctx, fmt.Sprintf(teamMemberPathFormat, teamID, escape(username))); err != nil {
		return fmt.Errorf("Could not add account %q to team %d: %w", username, teamID, err)
	}
	return nil
}
