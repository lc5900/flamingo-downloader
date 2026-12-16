package main

import (
	"context"
	"net"
	"time"

	"github.com/huin/goupnp/dcps/internetgateway1"
	"github.com/huin/goupnp/dcps/internetgateway2"
)

type peerGateway interface {
	LocalAddr() net.IP
	AddPortMappingCtx(context.Context, string, uint16, string, uint16, string, bool, string, uint32) error
	DeletePortMappingCtx(context.Context, string, uint16, string) error
}

func (e *engine) mapPeerPort() {
	aria := e.aria
	if aria.stopMapping != nil {
		return
	}
	ctx, cancel := context.WithCancel(e.ctx)
	aria.stopMapping = cancel
	port := aria.peerPort
	e.workers.Go(func() {
		discover, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		gateway := findPeerGateway(discover)
		if gateway == nil {
			return
		}
		ticker := time.NewTicker(20 * time.Minute)
		defer ticker.Stop()
		mapped := map[string]bool{}
		refresh := func() {
			attempt, done := context.WithTimeout(ctx, 3*time.Second)
			defer done()
			for _, protocol := range []string{"TCP", "UDP"} {
				if gateway.AddPortMappingCtx(attempt, "", port, protocol, port, gateway.LocalAddr().String(),
					true, "Flamingo BitTorrent", 1800) == nil {
					mapped[protocol] = true
				}
			}
		}
		refresh()
		for {
			select {
			case <-ctx.Done():
				cleanup, done := context.WithTimeout(context.Background(), 2*time.Second)
				defer done()
				for protocol := range mapped {
					_ = gateway.DeletePortMappingCtx(cleanup, "", port, protocol)
				}
				return
			case <-ticker.C:
				refresh()
			}
		}
	})
}

func findPeerGateway(ctx context.Context) peerGateway {
	discovery, cancel := context.WithTimeout(ctx, 2300*time.Millisecond)
	v2, _, _ := internetgateway2.NewWANIPConnection2ClientsCtx(discovery)
	cancel()
	for _, gateway := range v2 {
		if gateway.LocalAddr().IsPrivate() {
			return gateway
		}
	}
	v1, _, _ := internetgateway1.NewWANIPConnection1ClientsCtx(ctx)
	for _, gateway := range v1 {
		if gateway.LocalAddr().IsPrivate() {
			return gateway
		}
	}
	return nil
}
