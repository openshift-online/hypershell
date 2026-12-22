package repositories

import (
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/repoverify"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// repositoryToProto converts the stored model into the gRPC watch/list/get
// representation consumed by the control-plane declarative-import reconciler. It
// mirrors the REST presenter's field list (presenter.go), except that no gRPC
// message carries the registration challenge (PLAT-DATA-41).
func repositoryToProto(r *Repository, v view) *pb.Repository {
	out := &pb.Repository{
		Metadata: &pb.ObjectReference{
			Id:        r.ID,
			CreatedAt: timestamppb.New(r.CreatedAt),
			UpdatedAt: timestamppb.New(r.UpdatedAt),
			Kind:      "Repository",
			Href:      "/api/hypershell/ext/repositories/" + r.ID,
		},
		Name:                    r.Name,
		Url:                     r.Url,
		Provider:                r.Provider,
		SecretSourceId:          r.SecretSourceId,
		DefaultBranch:           r.DefaultBranch,
		ImportPath:              r.ImportPath,
		Status:                  r.Status,
		ForgeRepositoryId:       r.ForgeRepositoryID,
		ForgeOwnerId:            r.ForgeOwnerID,
		ForgeFullName:           r.ForgeFullName,
		ForgeDefaultBranch:      r.ForgeDefaultBranch,
		Registrant:              r.Registrant,
		Owners:                  repoverify.ParseOwners(r.Owners),
		VerificationState:       v.stateOf(r),
		VerificationReason:      v.reasonOf(r),
		ChallengeId:             repoverify.ChallengeID(r.ID),
		InstanceUrl:             v.instanceURL,
		VerifiedCommitSha:       r.VerifiedCommitSha,
		ImportSource:            v.importSource(),
		ImportAllowed:           v.importSource() != repoverify.ImportNone,
		VerificationMode:        string(v.mode),
		PendingExpiresAt:        timestampOrNil(v.status.PendingExpiresAt),
		VerifiedAt:              timestampOrNil(r.VerifiedAt),
		VerificationRequestedAt: timestampOrNil(r.VerificationRequestedAt),

		VerificationRequestAnsweredAt: timestampOrNil(r.VerificationRequestAnsweredAt),
		LastCheckedAt:                 timestampOrNil(r.LastCheckedAt),
		LastCheckReason:               r.LastCheckReason,
		LastCheckMessage:              r.LastCheckMessage,
	}
	if v.hasStatus {
		out.EnforceWouldBlock = v.status.EnforceWouldBlock
	}
	if r.PullRequestNumber != nil && r.PullRequestUrl != nil && v.stateOf(r) != repoverify.StateVerified {
		out.PullRequest = &pb.RepositoryPullRequest{
			Number: *r.PullRequestNumber,
			Url:    *r.PullRequestUrl,
			Title:  derefString(r.PullRequestTitle),
			Author: derefString(r.PullRequestAuthor),
		}
	}
	return out
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func timestampOrNil(t *time.Time) *timestamppb.Timestamp {
	if t == nil {
		return nil
	}
	return timestamppb.New(*t)
}
