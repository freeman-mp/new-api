package model

import (
	"testing"

	"github.com/QuantumNous/new-api/dto"
	"github.com/stretchr/testify/require"
)

func TestValidateSettingsRejectsNegativeRequestTimeout(t *testing.T) {
	setting := `{"request_timeout_seconds":-1}`
	channel := &Channel{Setting: &setting}

	err := channel.ValidateSettings()

	require.Error(t, err)
	require.Contains(t, err.Error(), "request_timeout_seconds")
}

func TestValidateSettingsAcceptsPositiveRequestTimeout(t *testing.T) {
	setting := `{"request_timeout_seconds":300}`
	channel := &Channel{Setting: &setting}

	require.NoError(t, channel.ValidateSettings())

	parsed := channel.GetSetting()
	require.Equal(t, 300, parsed.RequestTimeoutSeconds)
}

func TestSetSettingPersistsRequestTimeout(t *testing.T) {
	channel := &Channel{}

	channel.SetSetting(dto.ChannelSettings{RequestTimeoutSeconds: 180})

	require.NotNil(t, channel.Setting)
	require.Contains(t, *channel.Setting, `"request_timeout_seconds":180`)
}
