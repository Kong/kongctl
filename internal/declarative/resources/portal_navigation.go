package resources

import (
	"fmt"
	"strings"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
)

func init() {
	registerChildResourceType(
		ResourceTypePortalNavigation,
		func(rs *ResourceSet) *[]PortalNavigationResource { return &rs.PortalNavigations },
		AutoExplain[PortalNavigationResource](),
		childLoad[PortalNavigationResource, PortalResource]{
			family: ResourceTypePortal, extractOrder: 55, validateOrder: 75,
			validate:  validateChildRefs[PortalNavigationResource],
			nested:    func(p *PortalResource) *[]PortalNavigationResource { return &p.Navigations },
			setParent: func(r *PortalNavigationResource, ref string) { r.Portal = ref },
		},
		WithChildSyncScopeFrom(ResourceTypePortal, func(r *PortalNavigationResource) string { return r.Portal }),
	)
}

// PortalNavigationResource configures a portal sidebar navigation.
type PortalNavigationResource struct {
	kkComps.CreatePortalNavigationRequest `       yaml:",inline"          json:",inline"`
	Ref                                   string `yaml:"ref"              json:"ref"`
	Portal                                string `yaml:"portal,omitempty" json:"portal,omitempty"`
}

func (r PortalNavigationResource) GetType() ResourceType               { return ResourceTypePortalNavigation }
func (r PortalNavigationResource) GetRef() string                      { return r.Ref }
func (r PortalNavigationResource) GetMoniker() string                  { return r.Name }
func (r PortalNavigationResource) GetDependencies() []ResourceRef      { return nil }
func (r *PortalNavigationResource) SetDefaults()                       {}
func (r PortalNavigationResource) GetKonnectID() string                { return "" }
func (r PortalNavigationResource) GetKonnectMonikerFilter() string     { return "" }
func (r *PortalNavigationResource) TryMatchKonnectResource(_ any) bool { return false }
func (r PortalNavigationResource) GetParentRef() *ResourceRef {
	if r.Portal == "" {
		return nil
	}
	return &ResourceRef{Kind: ResourceTypePortal, Ref: r.Portal}
}

func (r PortalNavigationResource) Validate() error {
	if err := ValidateRef(r.Ref); err != nil {
		return err
	}
	if r.Name == "" {
		return fmt.Errorf("navigation name is required")
	}
	if len(r.ShowOnPathPrefixes) == 0 {
		return fmt.Errorf("navigation show_on_path_prefixes is required")
	}
	seen := make(map[string]bool)
	for _, prefix := range r.ShowOnPathPrefixes {
		if !strings.HasPrefix(prefix, "/") || seen[prefix] {
			return fmt.Errorf("navigation prefixes must be unique paths beginning with '/'")
		}
		seen[prefix] = true
	}
	if r.Groups == nil {
		return fmt.Errorf("navigation groups is required (use [] for no groups)")
	}
	for _, group := range r.Groups {
		if group.Links == nil {
			return fmt.Errorf("navigation group links is required")
		}
		if err := validateNavigationLinks(group.Links, 1); err != nil {
			return err
		}
	}
	return nil
}

func validateNavigationLinks(links []kkComps.NavigationLink, depth int) error {
	if depth > 3 && len(links) > 0 {
		return fmt.Errorf("navigation links support at most three levels")
	}
	for _, link := range links {
		if link.Text == "" || link.Href == "" || !link.Visibility.IsExact() {
			return fmt.Errorf("navigation links require text, href and valid visibility")
		}
		if err := validateNavigationLinks(link.Children, depth+1); err != nil {
			return err
		}
	}
	return nil
}
