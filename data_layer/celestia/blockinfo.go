package celestia

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	cometclient "github.com/cometbft/cometbft/rpc/client/http"

	"github.com/dymensionxyz/roller/utils/roller"
)

const rpcQueryTimeout = 15 * time.Second

// GetLatestBlock returns the latest DA (Data Availability) block information.
// It queries the CometBFT RPC `block` endpoint for the latest committed block
// and returns the block height and block ID hash.
func GetLatestBlock(raCfg roller.RollappConfig) (string, string, error) {
	cometClient, err := cometclient.New(raCfg.DA.RpcUrl, "/websocket")
	if err != nil {
		return "", "", fmt.Errorf("create celestia rpc client: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), rpcQueryTimeout)
	defer cancel()

	res, err := cometClient.Block(ctx, nil)
	if err != nil {
		return "", "", fmt.Errorf("query latest celestia block: %w", err)
	}

	return strconv.FormatInt(res.Block.Header.Height, 10), res.BlockID.Hash.String(), nil
}

// GetBlockByHeight returns the DA (Data Availability) block information for the given height.
// It queries the CometBFT RPC `block` endpoint at the requested height
// and returns the block height and block ID hash.
func GetBlockByHeight(h string, raCfg roller.RollappConfig) (string, string, error) {
	height, err := strconv.ParseInt(strings.TrimSpace(h), 10, 64)
	if err != nil {
		return "", "", fmt.Errorf("parse celestia block height %q: %w", h, err)
	}

	cometClient, err := cometclient.New(raCfg.DA.RpcUrl, "/websocket")
	if err != nil {
		return "", "", fmt.Errorf("create celestia rpc client: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), rpcQueryTimeout)
	defer cancel()

	res, err := cometClient.Block(ctx, &height)
	if err != nil {
		return "", "", fmt.Errorf("query celestia block %d: %w", height, err)
	}

	return strconv.FormatInt(res.Block.Header.Height, 10), res.BlockID.Hash.String(), nil
}

// ExtractHeightfromDAPath function extracts the celestia height from DA path that's
// available on the hub
func ExtractHeightfromDAPath(input string) (string, error) {
	parts := strings.Split(input, "|")
	if len(parts) < 2 {
		return "", fmt.Errorf("input string does not have enough parts")
	}
	return parts[1], nil
}

func ExtractNamespaceIDfromDAPath(input string) (string, error) {
	parts := strings.Split(input, "|")
	if len(parts) < 6 {
		return "", fmt.Errorf("input string does not have enough parts")
	}
	return parts[5], nil
}
