package rollapp

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/cometbft/cometbft/rpc/client"
	cometclient "github.com/cometbft/cometbft/rpc/client/http"
	cosmossdktypes "github.com/cosmos/cosmos-sdk/types"
	dymensiontypes "github.com/dymensionxyz/dymension/v3/x/rollapp/types"
	"github.com/pterm/pterm"

	"github.com/dymensionxyz/roller/cmd/consts"
	datalayer "github.com/dymensionxyz/roller/data_layer"
	"github.com/dymensionxyz/roller/utils/bash"
	bashutils "github.com/dymensionxyz/roller/utils/bash"
	"github.com/dymensionxyz/roller/utils/config"
	"github.com/dymensionxyz/roller/utils/filesystem"
	"github.com/dymensionxyz/roller/utils/keys"
	"github.com/dymensionxyz/roller/utils/roller"
	"github.com/dymensionxyz/roller/version"
)

const (
	minEvmDRSNewDAConfig  = "5"
	minWasmDRSNewDAConfig = "7"
)

func GetHomeDir(home string) string {
	return filepath.Join(home, consts.ConfigDirName.Rollapp)
}

func GetCurrentHeight() (*BlockInformation, error) {
	cmd := getCurrentBlockCmd()
	out, err := bashutils.ExecCommandWithStdout(cmd)
	if err != nil {
		return nil, err
	}

	var blockInfo BlockInformation
	err = json.Unmarshal(out.Bytes(), &blockInfo)
	if err != nil {
		return nil, err
	}

	return &blockInfo, nil
}

func getCurrentBlockCmd() *exec.Cmd {
	cmd := exec.Command(
		consts.Executables.RollappEVM,
		"q",
		"block",
	)
	return cmd
}

func GetInitialSequencerAddress(raID string, hd consts.HubData) (string, error) {
	cmd := GetShowRollappCmd(raID, hd)
	out, err := bashutils.ExecCommandWithStdout(cmd)
	if err != nil {
		fmt.Println(err)
	}

	var ra dymensiontypes.QueryGetRollappResponse
	_ = json.Unmarshal(out.Bytes(), &ra)

	return ra.Rollapp.InitialSequencer, nil
}

func IsInitialSequencer(addr, raID string, hd consts.HubData) (bool, error) {
	initSeqAddr, err := GetInitialSequencerAddress(raID, hd)
	if err != nil {
		return false, err
	}

	fmt.Printf("%s\n%s\n", addr, initSeqAddr)

	if strings.TrimSpace(addr) == strings.TrimSpace(initSeqAddr) {
		return true, nil
	}

	return false, nil
}

// TODO: most of rollapp utility functions should be tied to an entity
func IsRegistered(raID string, hd consts.HubData) (bool, error) {
	cmd := GetShowRollappCmd(raID, hd)
	_, err := bashutils.ExecCommandWithStdout(cmd)
	if err != nil {
		if strings.Contains(err.Error(), "NotFound") {
			return false, errors.New("rollapp not found ")
		}
		return false, err
	}

	return true, nil
}

func GetShowRollappCmd(raID string, hd consts.HubData) *exec.Cmd {
	cmd := exec.Command(
		consts.Executables.Dymension,
		"q",
		"rollapp",
		"show",
		raID,
		"-o", "json",
		"--node", hd.RpcUrl,
		"--chain-id", hd.ID,
	)

	return cmd
}

func GetRollappCmd(raID string, hd consts.HubData) *exec.Cmd {
	cmd := exec.Command(
		consts.Executables.Dymension,
		"q", "rollapp", "show",
		raID, "-o", "json", "--node", hd.RpcUrl, "--chain-id", hd.ID,
	)

	return cmd
}

type GetProposerResponse struct {
	ProposerAddr string `json:"proposerAddr"`
}

func GetCurrentProposerCmd(raID string, hd consts.HubData) *exec.Cmd {
	cmd := exec.Command(
		consts.Executables.Dymension,
		"q", "sequencer", "proposer",
		raID, "-o", "json", "--node", hd.RpcUrl, "--chain-id", hd.ID,
	)

	return cmd
}

func GetCurrentProposer(raID string, hd consts.HubData) (string, error) {
	cmd := GetCurrentProposerCmd(raID, hd)

	out, err := bashutils.ExecCommandWithStdout(cmd)
	if err != nil {
		return "", err
	}
	var resp GetProposerResponse

	err = json.Unmarshal(out.Bytes(), &resp)
	if err != nil {
		return "", err
	}

	return resp.ProposerAddr, nil
}

func RollappConfigDir(root string) string {
	return filepath.Join(root, consts.ConfigDirName.Rollapp, "config")
}

func GetRollappSequencerAddress(home string) (string, error) {
	seqKeyConfig := keys.KeyConfig{
		Dir:         consts.ConfigDirName.Rollapp,
		ID:          consts.KeysIds.RollappSequencer,
		ChainBinary: consts.Executables.RollappEVM,
		Type:        consts.EVM_ROLLAPP,
	}

	addr, err := seqKeyConfig.Address(home)
	if err != nil {
		return "", err
	}

	return addr, nil
}

func GetMetadataFromChain(
	raID string,
	hd consts.HubData,
) (*ShowRollappResponse, error) {
	var raResponse ShowRollappResponse
	getRollappCmd := GetRollappCmd(raID, hd)

	out, err := bash.ExecCommandWithStdout(getRollappCmd)
	if err != nil {
		return nil, err
	}

	err = json.Unmarshal(out.Bytes(), &raResponse)
	if err != nil {
		return nil, err
	}

	return &raResponse, nil
}

// TODO: should be refactored into multiple functions
func PopulateRollerConfigWithRaMetadataFromChain(
	home, raID string,
	hd consts.HubData,
	kb consts.SupportedKeyringBackend,
) (*roller.RollappConfig, error) {
	var cfg roller.RollappConfig
	raResponse, err := GetMetadataFromChain(raID, hd)
	if err != nil {
		return nil, err
	}

	vmt, _ := consts.ToVMType(strings.ToLower(raResponse.Rollapp.VmType))

	rollerConfigExists, err := filesystem.DoesFileExist(roller.GetConfigPath(home))
	if err != nil {
		return nil, err
	}

	// TODO: not sure why we overpopulate existing config
	if rollerConfigExists {
		pterm.Info.Println(
			"existing roller configuration found, retrieving keyring backend from it",
		)
		rollerData, err := roller.LoadConfig(home)
		if err != nil {
			pterm.Error.Printf("failed to load roller config: %v\n", err)
			return nil, err
		}
		if rollerData.KeyringBackend == "" {
			if kb.Zero() {
				pterm.Info.Println(
					"keyring backend not set in roller config, retrieving it from environment",
				)
				kb = keys.KeyringBackendFromEnv(hd.Environment)
			}
		} else {
			kb = rollerData.KeyringBackend
		}
		cfg = rollerData
	} else if kb.Zero() {
		pterm.Info.Println("no existing roller configuration found, retrieving keyring backend from environment")
		kb = keys.KeyringBackendFromEnv(hd.Environment)
	}

	genesisTmpDir, err := os.MkdirTemp(os.TempDir(), "genesis-file")
	if err != nil {
		return nil, err
	}
	// nolint: errcheck
	defer os.RemoveAll(genesisTmpDir)

	genesisPath := filepath.Join(RollappConfigDir(genesisTmpDir), "genesis.json")
	err = filesystem.DownloadGenesisFile(raResponse.Rollapp.Metadata.GenesisUrl, genesisPath)
	if err != nil {
		pterm.Error.Println("failed to download genesis file: ", err)
		return nil, err
	}
	as, err := GetAppStateFromGenesisFile(genesisTmpDir)
	if err != nil {
		return nil, err
	}

	DAData, err := datalayer.GetDaInfo(hd.Environment, as.RollappParams.Params.Da)
	if err != nil {
		return nil, fmt.Errorf("failed to get DA info: %w", err)
	}

	var baseDenom string
	if raResponse.Rollapp.GenesisInfo.NativeDenom != nil &&
		raResponse.Rollapp.GenesisInfo.NativeDenom.Base != "" {
		baseDenom = raResponse.Rollapp.GenesisInfo.NativeDenom.Base
	} else {
		pterm.Info.Println("no native denom found, assuming token-less rollapp and using the staking denom")
		baseDenom = as.Staking.Params.BondDenom
	}

	cfg = roller.RollappConfig{
		Home:                 home,
		RollerVersion:        version.BuildVersion,
		KeyringBackend:       kb,
		GenesisHash:          raResponse.Rollapp.GenesisInfo.GenesisChecksum,
		GenesisUrl:           raResponse.Rollapp.Metadata.GenesisUrl,
		RollappID:            raResponse.Rollapp.RollappId,
		Environment:          hd.ID,
		RollappVMType:        vmt,
		RollappBinary:        consts.Executables.RollappEVM,
		RollappBinaryVersion: "",
		Bech32Prefix:         raResponse.Rollapp.GenesisInfo.Bech32Prefix,
		BaseDenom:            baseDenom,
		Denom:                baseDenom,
		Decimals:             18,
		MinGasPrices:         "0",
		HubData:              hd,
		DA:                   *DAData,
		HealthAgent:          roller.HealthAgentConfig{},
	}

	return &cfg, nil
}

func Show(raID string, hd consts.HubData) (*ShowRollappResponse, error) {
	getRaCmd := GetRollappCmd(raID, hd)
	var raResponse ShowRollappResponse

	out, err := bashutils.ExecCommandWithStdout(getRaCmd)
	if err != nil {
		return nil, err
	}

	err = json.Unmarshal(out.Bytes(), &raResponse)
	if err != nil {
		return nil, err
	}

	return &raResponse, nil
}

func IsDaConfigNewFormat(drsVersion string, evmType string) bool {
	if drsVersion >= minEvmDRSNewDAConfig && "evm" == evmType ||
		drsVersion >= minWasmDRSNewDAConfig && "wasm" == evmType {
		return true
	}
	return false
}

func IsDAConfigMigrationRequired(oldDRS string, newDRS string, evmType string) bool {
	if oldDRS >= minEvmDRSNewDAConfig && "evm" == evmType {
		return false
	}
	if oldDRS >= minWasmDRSNewDAConfig && "wasm" == evmType {
		return false
	}
	if newDRS < minEvmDRSNewDAConfig && "evm" == evmType {
		return false
	}
	if newDRS < minWasmDRSNewDAConfig && "wasm" == evmType {
		return false
	}
	return true
}

type RaParams struct {
	Params MinSequencerBond `json:"params"`
}

type MinSequencerBond struct {
	MinSequencerBondGlobal cosmossdktypes.Coin `json:"min_sequencer_bond_global"`
}

func GetRollappParams(hd consts.HubData) (*RaParams, error) {
	var resp RaParams
	cmd := exec.Command(
		consts.Executables.Dymension,
		"q",
		"rollapp",
		"params",
		"--node",
		hd.RpcUrl,
		"--chain-id",
		hd.ID,
		"-o",
		"json",
	)

	out, err := bash.ExecCommandWithStdout(cmd)
	if err != nil {
		return nil, err
	}

	err = json.Unmarshal(out.Bytes(), &resp)
	if err != nil {
		return nil, err
	}

	return &resp, nil
}

func GetDrsVersionFromChain(rollappID string, hd consts.HubData) (string, error) {
	rpc, err := fetchRollappRpcFromChain(rollappID, hd)
	if err != nil {
		return "", err
	}

	drsVersion, err := getDrsVersionFromNode(rpc)
	if err != nil {
		return "", err
	}

	return strconv.Itoa(drsVersion), nil
}

const (
	rollappParamsQueryPath = "/rollapp.params.types.Query/Params"

	protoWireVarint  = 0
	protoWireFixed64 = 1
	protoWireBytes   = 2
	protoWireFixed32 = 5
)

func getDrsVersionFromNode(rpcEndpoint string) (int, error) {
	rpc := strings.TrimSpace(rpcEndpoint)
	if rpc == "" {
		rpc = consts.DefaultRollappRPC
	}

	cometClient, err := cometclient.New(rpc, "/websocket")
	if err != nil {
		return 0, fmt.Errorf("create rollapp rpc client: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	res, err := cometClient.ABCIQueryWithOptions(
		ctx,
		rollappParamsQueryPath,
		nil,
		client.ABCIQueryOptions{},
	)
	if err != nil {
		return 0, fmt.Errorf("query rollapp params: %w", err)
	}
	if res.Response.Code != 0 {
		return 0, fmt.Errorf(
			"query rollapp params failed with code %d: %s",
			res.Response.Code,
			res.Response.Log,
		)
	}

	drsVersion, err := decodeDrsVersion(res.Response.Value)
	if err != nil {
		return 0, fmt.Errorf("decode rollapp params: %w", err)
	}

	return drsVersion, nil
}

// decodeDrsVersion decodes QueryParamsResponse{params=1} from the
// rollappparams module and extracts Params.drs_version (field 2).
// See dymension-rdk proto/rollappparams/{query,params}.proto.
func decodeDrsVersion(value []byte) (int, error) {
	var params []byte
	for len(value) > 0 {
		key, n := binary.Uvarint(value)
		if n <= 0 {
			return 0, errors.New("invalid protobuf key in query params response")
		}
		value = value[n:]

		fieldNum := int(key >> 3)
		wireType := int(key & 0x7)

		payload, rest, err := consumeProtoValue(value, wireType)
		if err != nil {
			return 0, err
		}
		value = rest

		if fieldNum == 1 && wireType == protoWireBytes {
			params = payload
		}
	}
	if params == nil {
		return 0, errors.New("params field missing in query params response")
	}

	for len(params) > 0 {
		key, n := binary.Uvarint(params)
		if n <= 0 {
			return 0, errors.New("invalid protobuf key in params")
		}
		params = params[n:]

		fieldNum := int(key >> 3)
		wireType := int(key & 0x7)

		if fieldNum == 2 && wireType == protoWireVarint {
			v, m := binary.Uvarint(params)
			if m <= 0 {
				return 0, errors.New("invalid drs_version varint")
			}
			return int(v), nil
		}

		_, rest, err := consumeProtoValue(params, wireType)
		if err != nil {
			return 0, err
		}
		params = rest
	}

	return 0, nil
}

func consumeProtoValue(b []byte, wireType int) ([]byte, []byte, error) {
	switch wireType {
	case protoWireVarint:
		_, n := binary.Uvarint(b)
		if n <= 0 {
			return nil, nil, errors.New("invalid protobuf varint")
		}
		return b[:n], b[n:], nil
	case protoWireFixed64:
		if len(b) < 8 {
			return nil, nil, errors.New("truncated protobuf fixed64")
		}
		return b[:8], b[8:], nil
	case protoWireBytes:
		length, n := binary.Uvarint(b)
		if n <= 0 {
			return nil, nil, errors.New("invalid protobuf bytes length")
		}
		b = b[n:]
		if length > uint64(len(b)) {
			return nil, nil, errors.New("truncated protobuf bytes")
		}
		size := int(length)
		return b[:size], b[size:], nil
	case protoWireFixed32:
		if len(b) < 4 {
			return nil, nil, errors.New("truncated protobuf fixed32")
		}
		return b[:4], b[4:], nil
	default:
		return nil, nil, fmt.Errorf("unsupported protobuf wire type %d", wireType)
	}
}

func fetchRollappRpcFromChain(raID string, hd consts.HubData) (string, error) {
	proposer, err := GetCurrentProposer(raID, hd)
	if err != nil {
		return "", err
	}
	if proposer == "" {
		return "", errors.New("no proposer found for rollapp")
	}

	cmd := exec.Command(
		consts.Executables.Dymension,
		"q", "sequencer", "show-sequencer",
		proposer, "-o", "json", "--node", hd.RpcUrl, "--chain-id", hd.ID,
	)

	out, err := bash.ExecCommandWithStdout(cmd)
	if err != nil {
		return "", err
	}

	var resp struct {
		Sequencer struct {
			Metadata struct {
				Rpcs []string `json:"rpcs"`
			} `json:"metadata"`
		} `json:"sequencer"`
	}

	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		return "", err
	}

	if len(resp.Sequencer.Metadata.Rpcs) == 0 {
		return "", errors.New("no rpc endpoints found in sequencer metadata")
	}

	rpc := strings.TrimSpace(resp.Sequencer.Metadata.Rpcs[0])
	if rpc == "" {
		return "", errors.New("empty rpc endpoint in sequencer metadata")
	}

	if !strings.HasPrefix(rpc, "http://") && !strings.HasPrefix(rpc, "https://") {
		rpc = "https://" + rpc
	}
	rpc = config.AddHttpsPortIfNeeded(rpc)

	return rpc, nil
}

func getGenesisFilePath(root string) string {
	return filepath.Join(
		RollappConfigDir(root),
		"genesis.json",
	)
}

func GetAppStateFromGenesisFile(home string) (*AppState, error) {
	genesisFile, err := os.Open(getGenesisFilePath(home))
	if err != nil {
		return nil, fmt.Errorf("error opening file: %v", err)
	}
	// nolint:errcheck
	defer genesisFile.Close()

	var gs struct {
		AppState AppState `json:"app_state"`
	}
	err = json.NewDecoder(genesisFile).Decode(&gs)
	if err != nil {
		return nil, fmt.Errorf("error unmarshaling genesis file: %v", err)
	}

	as := gs.AppState

	return &as, err
}

type AppState struct {
	Bank          Bank          `json:"bank"`
	RollappParams RollappParams `json:"rollappparams"`
	FeeMarket     *FeeMarket    `json:"feemarket"`
	Staking       *Staking      `json:"staking"`
}

type Staking struct {
	Params *StakingParams `json:"params"`
}

type StakingParams struct {
	BondDenom         string `json:"bond_denom"`
	HistoricalEntries uint64 `json:"historical_entries"`
	MaxEntries        uint32 `json:"max_entries"`
	MaxValidators     uint32 `json:"max_validators"`
	MinCommissionRate string `json:"min_commission_rate"`
	UnbondingTime     string `json:"unbonding_time"`
}

type FeeMarket struct {
	Params *FeeMarketParams `json:"params"`
}

type FeeMarketParams struct {
	BaseFee                  string `json:"base_fee"`
	BaseFeeChangeDenominator int    `json:"base_fee_change_denominator"`
	ElasticityMultiplier     int    `json:"elasticity_multiplier"`
	EnableHeight             string `json:"enable_height"`
	MinGasMultiplier         string `json:"min_gas_multiplier"`
	MinGasPrice              string `json:"min_gas_price"`
	NoBaseFee                bool   `json:"no_base_fee"`
}

type Bank struct {
	Supply []Denom `json:"supply"`
}

type RollappParams struct {
	Params struct {
		Da           string                  `json:"da"`
		DrsVersion   int                     `json:"drs_version"`
		MinGasPrices cosmossdktypes.DecCoins `json:"min_gas_prices"`
	} `json:"params"`
}

type Denom struct {
	Denom string `json:"denom"`
}
