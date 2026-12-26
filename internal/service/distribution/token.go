package distribution

import (
	"context"
	"errors"
	"strconv"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	databasev1 "github.com/tbxark/apds/api/database/v1"
	distributionv1 "github.com/tbxark/apds/api/distribution/v1"
	"github.com/tbxark/apds/internal/biz/distribution"
)

var _ distributionv1.TokenServiceHTTPServer = (*Service)(nil)

func (s *Service) CreateToken(ctx context.Context, req *distributionv1.CreateTokenRequest) (*distributionv1.CreateTokenResponse, error) {
	id, err := projectID(req.GetProjectId())
	if err != nil {
		return nil, err
	}
	row, secret, err := s.uc.CreateToken(ctx, id, req.GetName())
	if errors.Is(err, distribution.ErrProjectNotFound) {
		return nil, distributionv1.ProjectError_PROJECT_ERROR_NOT_FOUND
	}
	if err != nil {
		return nil, distributionv1.TokenError_TOKEN_ERROR_UNSPECIFIED.Join(err)
	}
	return &distributionv1.CreateTokenResponse{Token: toToken(row), Secret: secret}, nil
}

func (s *Service) ListTokens(ctx context.Context, req *distributionv1.ListTokensRequest) (*distributionv1.ListTokensResponse, error) {
	pageSize := int(req.GetPageSize())
	if pageSize == 0 {
		pageSize = 20
	}
	id, err := projectID(req.GetProjectId())
	if err != nil {
		return nil, err
	}
	rows, count, err := s.uc.ListTokens(ctx, id, req.GetPage(), pageSize)
	if errors.Is(err, distribution.ErrProjectNotFound) {
		return nil, distributionv1.ProjectError_PROJECT_ERROR_NOT_FOUND
	}
	if err != nil {
		return nil, distributionv1.TokenError_TOKEN_ERROR_UNSPECIFIED.Join(err)
	}
	out := make([]*distributionv1.Token, 0, len(rows))
	for _, row := range rows {
		out = append(out, toToken(row))
	}
	totalPage := 0
	if count > 0 {
		totalPage = 1 + (count-1)/pageSize
	}
	return &distributionv1.ListTokensResponse{
		Tokens:    out,
		TotalSize: int64(count),
		TotalPage: int64(totalPage),
	}, nil
}

func (s *Service) RevokeToken(ctx context.Context, req *distributionv1.RevokeTokenRequest) (*distributionv1.RevokeTokenResponse, error) {
	id, err := strconv.ParseInt(req.GetTokenId(), 10, 64)
	if err != nil || id <= 0 {
		return nil, distributionv1.CommonError_COMMON_ERROR_INVALID_PARAMETER
	}
	err = s.uc.RevokeToken(ctx, id)
	if errors.Is(err, distribution.ErrTokenNotFound) {
		return nil, distributionv1.TokenError_TOKEN_ERROR_NOT_FOUND
	}
	if err != nil {
		return nil, distributionv1.TokenError_TOKEN_ERROR_UNSPECIFIED.Join(err)
	}
	return &distributionv1.RevokeTokenResponse{TokenId: req.GetTokenId()}, nil
}

func toToken(row *databasev1.Token) *distributionv1.Token {
	return &distributionv1.Token{
		Id:         strconv.FormatInt(row.Id, 10),
		Name:       row.Name,
		Prefix:     row.Prefix,
		CreatedAt:  timestamppb.New(time.Unix(row.CreatedAt, 0).UTC()),
		LastUsedAt: unixTS(row.LastUsedAt),
	}
}
