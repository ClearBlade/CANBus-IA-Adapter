package main

// AdapterConfig holds the configuration for the CAN adapter
type AdapterConfig struct {
    SystemKey           string
    SystemSecret        string
    ServiceAccount      string
    ServiceAccountToken string
    DeviceName          string
    DeviceActiveKey     string // Added for device authentication
    PlatformURL         string
    MessagingURL        string
    DBCFiles            []string
    CANChannels         []CANChannelConfig
}

// CANChannelConfig holds the configuration for a CAN channel
type CANChannelConfig struct {
    ID        string
    Interface string
    BitRate   int
    DBCFile   string
}

// DBCConfig holds the parsed DBC file configuration
type DBCConfig struct {
    Messages map[uint32]*MessageConfig
}

// MessageConfig holds the configuration for a CAN message
type MessageConfig struct {
    Name    string
    ID      uint32
    Length  uint8
    Signals map[string]*SignalConfig
}

// SignalConfig holds the configuration for a CAN signal
type SignalConfig struct {
    Name         string
    StartBit     uint8
    Length       uint8
    Factor       float64
    Offset       float64
    Unit         string
    IsBigEndian  bool
    IsSigned     bool
}

// CANChannel represents a CAN interface with its configuration
type CANChannel struct {
    config    CANChannelConfig
    dbcConfig *DBCConfig
} 