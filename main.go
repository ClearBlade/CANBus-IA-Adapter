package main

import (
    "flag"
    "log"
    "os"
    "os/signal"
    "syscall"
)

// CANInterfaceConfig matches the original adapter's interface configuration
type CANInterfaceConfig struct {
    Interface string `json:"interface"`
    Bitrate   int    `json:"bitrate"`
    DBCFile   string `json:"dbc_file"`
}

func main() {
    // Parse command line flags
    systemKey := flag.String("system-key", "", "ClearBlade system key")
    systemSecret := flag.String("system-secret", "", "ClearBlade system secret")
    deviceName := flag.String("device-name", "", "ClearBlade JWT token (username)")
    deviceActiveKey := flag.String("device-key", "", "ClearBlade device secret (password)")
    platformURL := flag.String("platform-url", "http://localhost:9000", "ClearBlade platform URL")
    messagingURL := flag.String("messaging-url", "localhost:2883", "ClearBlade messaging URL")
    dbcFile := flag.String("dbc-file", "", "DBC file path")
    canChannel := flag.String("can-channel", "", "CAN channel name")
    logLevel := flag.String("log-level", "info", "Log level (debug, info, warn, error)")
    testMode := flag.Bool("test-mode", false, "Run in test mode")
    flag.Parse()

    // Check for environment variables if flags are not set
    if *systemKey == "" {
        *systemKey = os.Getenv("CB_SYSTEM_KEY")
    }
    if *systemSecret == "" {
        *systemSecret = os.Getenv("CB_SYSTEM_SECRET")
    }
    if *deviceName == "" {
        *deviceName = os.Getenv("CB_DEVICE_NAME")
    }
    if *deviceActiveKey == "" {
        *deviceActiveKey = os.Getenv("CB_DEVICE_ACTIVE_KEY")
    }

    // Validate required flags
    if *systemKey == "" || *systemSecret == "" {
        log.Fatal("System key and secret are required")
    }
    if *deviceName == "" {
        log.Fatal("Device name is required")
    }
    if *deviceActiveKey == "" {
        log.Fatal("Device key is required")
    }
    if *dbcFile == "" {
        log.Fatal("DBC file is required")
    }
    if *canChannel == "" {
        log.Fatal("CAN channel is required")
    }

    // Create adapter configuration
    config := &AdapterConfig{
        SystemKey:       *systemKey,
        SystemSecret:    *systemSecret,
        DeviceName:      *deviceName,
        DeviceActiveKey: *deviceActiveKey,
        PlatformURL:     *platformURL,
        MessagingURL:    *messagingURL,
    }

    // Add single CAN channel configuration
    config.CANChannels = append(config.CANChannels, CANChannelConfig{
        ID:        *canChannel,
        Interface: *canChannel,
        BitRate:   500000, // Default bitrate
        DBCFile:   *dbcFile,
    })
    config.DBCFiles = append(config.DBCFiles, *dbcFile)

    // Set log level
    if *logLevel == "debug" {
        log.SetFlags(log.LstdFlags | log.Lshortfile)
    }

    log.Printf("Starting CAN adapter v2 in %s mode", *logLevel)
    log.Printf("Using device: %s", *deviceName)
    if *testMode {
        log.Printf("Running in test mode")
    }

    // Create and start adapter v2
    _, err := NewCANAdapterV2(config)
    if err != nil {
        log.Fatalf("Failed to create adapter: %v", err)
    }

    // Wait for interrupt signal
    sigChan := make(chan os.Signal, 1)
    signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

    log.Printf("CAN adapter v2 started. Press Ctrl+C to exit.")
    log.Printf("Listening for raw CAN frames on canbus/{channel}/send")
    log.Printf("Publishing decoded messages to canbus/{channel}/adapterread")
    <-sigChan
    log.Printf("Shutting down...")
} 