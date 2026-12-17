package rbac

// GatewayCreator is the read-time creator of a gateway (PLAT-DATA-36): the
// user of the oldest live gateway:owner binding. Name is the username of a
// human creator, or the current name of the PlatformServiceAccount when the
// creator is its account user. ServiceAccountID is set only in that case.
type GatewayCreator struct {
	Name             string
	ServiceAccountID string
}
