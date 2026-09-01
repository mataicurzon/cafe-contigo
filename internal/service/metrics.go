package service

import "context"

type MetricService struct{}

func NewMetricService() *MetricService { return &MetricService{} }

type GetMetricsInput struct {
	SessionID string
}

func (s *MetricService) GetMetrics(ctx context.Context, in GetMetricsInput) error {
	return ErrNotImplemented
}
