package main

import (
    "encoding/hex"
    "encoding/json"
    "fmt"
    "log"
    "strconv"
    "strings"
    "sync"
    "time"

    cb "github.com/clearblade/Go-SDK/v3"
    mqttTypes "github.com/clearblade/mqtt_parsing"
    mqtt "github.com/clearblade/paho.mqtt.golang"
    "go.einride.tech/can"
)

type CANAdapterV2 struct {
    deviceClient *cb.DeviceClient
    topicRoot    string
    dbcFiles     map[string]*DBCConfig
    canChannels  map[string]*CANChannel
    mu           sync.RWMutex
    messageChannels map[string]<-chan *mqttTypes.Publish
    config       *AdapterConfig
}

func NewCANAdapterV2(config *AdapterConfig) (*CANAdapterV2, error) {
    adapter := &CANAdapterV2{
        dbcFiles:    make(map[string]*DBCConfig),
        canChannels: make(map[string]*CANChannel),
        topicRoot:   "canbus", // Default topic root
        messageChannels: make(map[string]<-chan *mqttTypes.Publish),
        config:      config,
    }
    
    // Initialize ClearBlade client with service account authentication
    if err := adapter.initClearBladeClient(config); err != nil {
        return nil, fmt.Errorf("failed to initialize ClearBlade client: %v", err)
    }
    
    // Load DBC files
    if err := adapter.loadDBCFiles(config.DBCFiles); err != nil {
        return nil, fmt.Errorf("failed to load DBC files: %v", err)
    }
    
    // Initialize CAN channels
    if err := adapter.initCANChannels(config.CANChannels); err != nil {
        return nil, fmt.Errorf("failed to initialize CAN channels: %v", err)
    }
    
    return adapter, nil
}

// Initialize ClearBlade client with service account authentication
func (a *CANAdapterV2) initClearBladeClient(config *AdapterConfig) error {
    log.Printf("Initializing ClearBlade client with device: %s", config.DeviceName)
    log.Printf("Connecting to platform: %s", config.PlatformURL)
    log.Printf("Connecting to messaging: %s", config.MessagingURL)
    log.Printf("Using system key: %s", config.SystemKey)
    log.Printf("Device name: %s", config.DeviceName)
    log.Printf("Device active key: %s", config.DeviceActiveKey)
    
    // Create device client with device authentication
    log.Printf("Creating device client with username: %s, password: %s", config.DeviceName, config.DeviceActiveKey)
    a.deviceClient = cb.NewDeviceClientWithAddrs(
        config.PlatformURL,
        config.MessagingURL,
        config.SystemKey,
        config.SystemSecret,
        config.DeviceName,
        config.DeviceActiveKey,
    )
    
    // Authenticate first (like the Modbus adapter)
    log.Printf("Authenticating device...")
    for _, err := a.deviceClient.Authenticate(); err != nil; {
        log.Printf("Error authenticating device: %v", err)
        log.Printf("Will retry in 1 minute...")
        time.Sleep(time.Duration(time.Minute * 1))
        _, err = a.deviceClient.Authenticate()
    }
    log.Printf("Device authenticated successfully")
    
    // Set up MQTT callbacks
    callbacks := cb.Callbacks{
        OnConnectionLostCallback: a.onConnectLost,
        OnConnectCallback:        a.onConnect,
    }
    
    // Initialize MQTT connection
    clientID := config.DeviceName + "-" + strconv.Itoa(int(time.Now().Unix()))
    if err := a.deviceClient.InitializeMQTTWithCallback(clientID, "", 30, nil, nil, &callbacks); err != nil {
        return fmt.Errorf("failed to initialize MQTT connection: %v", err)
    }
    
    return nil
}

func (a *CANAdapterV2) loadDBCFiles(dbcPaths []string) error {
    for _, path := range dbcPaths {
        config, err := parseDBCFile(path)
        if err != nil {
            return fmt.Errorf("failed to parse DBC file %s: %v", path, err)
        }
        a.dbcFiles[path] = config
        log.Printf("Loaded DBC file: %s with %d messages", path, len(config.Messages))
    }
    return nil
}

func (a *CANAdapterV2) initCANChannels(configs []CANChannelConfig) error {
    for _, config := range configs {
        dbcConfig, ok := a.dbcFiles[config.DBCFile]
        if !ok {
            return fmt.Errorf("DBC file not loaded for channel %s: %s", config.ID, config.DBCFile)
        }
        channel := &CANChannel{
            config:    config,
            dbcConfig: dbcConfig,
        }
        a.canChannels[config.ID] = channel
        log.Printf("Initialized CAN channel: %s with DBC file: %s", config.ID, config.DBCFile)
    }
    return nil
}

// MQTT connection callbacks
func (a *CANAdapterV2) onConnectLost(client mqtt.Client, err error) {
    log.Printf("Lost connection to ClearBlade MQTT broker: %v", err)
}

func (a *CANAdapterV2) onConnect(client mqtt.Client) {
    log.Printf("Connected to ClearBlade MQTT broker")
    
    // Hardcode subscription topic
    topic := "canbus/can0/send"
    log.Printf("[DEBUG] Attempting to subscribe to topic: %s", topic)
    messageChannel, err := a.deviceClient.Subscribe(topic, 0)
    if err != nil {
        log.Printf("[ERROR] Failed to subscribe to topic %s: %v", topic, err)
    } else {
        log.Printf("[DEBUG] Successfully subscribed to topic: %s", topic)
        // Store in messageChannels map for compatibility
        if a.messageChannels == nil {
            a.messageChannels = make(map[string]<-chan *mqttTypes.Publish)
        }
        a.messageChannels["can0"] = messageChannel
    }
    
    // Start message listener for hardcoded channel
    go a.messageListener("can0", messageChannel)
    
    // Send startup message to ClearBlade Edge after subscriptions are set up
    startupMessage := map[string]interface{}{
        "adapter": "can-adapter-v2",
        "status": "started",
        "timestamp": time.Now().UnixNano(),
        "channels": []string{"can0"},
    }
    startupData, err := json.Marshal(startupMessage)
    if err != nil {
        log.Printf("Failed to marshal startup message: %v", err)
    } else {
        startupTopic := "canbus/adapter/status"
        if err := a.deviceClient.Publish(startupTopic, startupData, 0); err != nil {
            log.Printf("Failed to publish startup message: %v", err)
        } else {
            log.Printf("Published startup message to %s: %s", startupTopic, string(startupData))
        }
    }
}

// Message listener for incoming MQTT messages
func (a *CANAdapterV2) messageListener(channelID string, messageChannel <-chan *mqttTypes.Publish) {
    for {
        select {
        case message, ok := <-messageChannel:
            if ok {
                log.Printf("[DEBUG] Received message on topic: %s, payload: %s", message.Topic.Whole, string(message.Payload))
                a.handleMQTTMessage(channelID, message)
            }
        }
    }
}

// Handle incoming MQTT messages
func (a *CANAdapterV2) handleMQTTMessage(channelID string, message *mqttTypes.Publish) {
    log.Printf("Received message on topic: %s", message.Topic.Whole)
    
    // Parse the message payload
    var payload map[string]interface{}
    if err := json.Unmarshal(message.Payload, &payload); err != nil {
        log.Printf("Failed to parse message payload: %v", err)
        return
    }
    
    log.Printf("Processing raw CAN frame for channel %s: %+v", channelID, payload)
    
    // Extract CAN ID and data
    canID, ok := payload["id"].(float64)
    if !ok {
        log.Printf("Invalid CAN ID in payload")
        return
    }
    
    // Handle different payload formats
    var canData []byte
    if canDataStr, ok := payload["can_data"].(string); ok {
        // Hex string format
        var err error
        canData, err = hex.DecodeString(canDataStr)
        if err != nil {
            log.Printf("Failed to decode CAN data: %v", err)
            return
        }
    } else if dataMap, ok := payload["data"].(map[string]interface{}); ok {
        // Decoded data format - we need to encode it back to CAN frame
        // This is a simplified approach - in practice you'd need the DBC to encode
        log.Printf("Received decoded data, would need DBC to re-encode: %+v", dataMap)
        return
    } else {
        log.Printf("Invalid CAN data format in payload")
        return
    }
    
    // Create a CAN frame
    frame := can.Frame{
        ID:     uint32(canID),
        Length: uint8(len(canData)),
        Data:   [8]byte{}, // Initialize with zeros
    }
    
    // Copy data to frame
    for i := 0; i < len(canData) && i < 8; i++ {
        frame.Data[i] = canData[i]
    }
    
    log.Printf("Decoded CAN frame: ID=0x%03X, Data=%s", frame.ID, hex.EncodeToString(canData))
    
    // Debug GPS messages specifically
    if frame.ID == 2566845438 {
        log.Printf("GPS Debug - CAN frame data: %02X %02X %02X %02X %02X %02X %02X %02X", 
                  frame.Data[0], frame.Data[1], frame.Data[2], frame.Data[3],
                  frame.Data[4], frame.Data[5], frame.Data[6], frame.Data[7])
    }
    
    // Process the CAN message
    if err := a.handleCANMessage(channelID, frame); err != nil {
        log.Printf("Failed to handle CAN message: %v", err)
    }
}

func (a *CANAdapterV2) handleCANMessage(channelID string, frame can.Frame) error {
    channel, ok := a.canChannels[channelID]
    if !ok {
        return fmt.Errorf("unknown CAN channel: %s", channelID)
    }
    
    // Look up message definition
    msgConfig, ok := channel.dbcConfig.Messages[frame.ID]
    if !ok {
        log.Printf("Unknown message ID 0x%03X - no DBC definition found", frame.ID)
        return nil
    }
    
    log.Printf("Found DBC definition for message: %s (ID: 0x%03X)", msgConfig.Name, frame.ID)
    
    // Decode signals using DBC definitions
    signals := make(map[string]interface{})
    units := make(map[string]string)
    
    // Generic signal decoding for all message types (OBD2, J1939, etc.)
    for name, signal := range msgConfig.Signals {
        var value interface{}
        
        // Special handling for 32-bit signals that span across multiple bytes
        // This handles both OBD2 and J1939 32-bit signals correctly
        if signal.Length == 32 {
            value = a.extract32BitSignal(frame, signal)
        } else {
            // Use the standard bit extraction methods for other signals
            if signal.IsBigEndian {
                if signal.IsSigned {
                    value = frame.Data.SignedBitsBigEndian(signal.StartBit, signal.Length)
                } else {
                    value = frame.Data.UnsignedBitsBigEndian(signal.StartBit, signal.Length)
                }
            } else {
                if signal.IsSigned {
                    value = frame.Data.SignedBitsLittleEndian(signal.StartBit, signal.Length)
                } else {
                    value = frame.Data.UnsignedBitsLittleEndian(signal.StartBit, signal.Length)
                }
            }
        }
        
        // Apply scaling and offset
        if signal.Factor != 1.0 || signal.Offset != 0.0 {
            value = a.applyScaling(value, signal.Factor, signal.Offset)
        }
        
        // Create readable signal name based on DBC file type
        readableName := a.createReadableSignalName(frame.ID, name, signal, channel.config.DBCFile)
        signals[readableName] = value
        
        // Store units for this signal
        if signal.Unit != "" {
            units[readableName] = signal.Unit
        }
        
        log.Printf("Decoded signal %s: %v (raw: %v, factor: %f, offset: %f, unit: %s)", 
                   readableName, value, value, signal.Factor, signal.Offset, signal.Unit)
        
        // Special debug for GPS coordinates
        if signal.Name == "Latitude" || signal.Name == "Longitude" {
            log.Printf("GPS Debug - Signal: %s, StartBit: %d, Length: %d, IsBigEndian: %v, IsSigned: %v, Raw: %v, Factor: %f, Offset: %f, Scaled: %v", 
                      signal.Name, signal.StartBit, signal.Length, signal.IsBigEndian, signal.IsSigned, value, signal.Factor, signal.Offset, value)
            
            // Additional debug: show the raw bytes being processed
            log.Printf("GPS Debug - Raw CAN data bytes: %02X %02X %02X %02X %02X %02X %02X %02X", 
                      frame.Data[0], frame.Data[1], frame.Data[2], frame.Data[3],
                      frame.Data[4], frame.Data[5], frame.Data[6], frame.Data[7])
        }
    }
    
    // Create human-readable message payload for ClearBlade Edge
    payload := map[string]interface{}{
        "id": frame.ID,
        "can_id": fmt.Sprintf("0x%03X", frame.ID),
        "dbc_message": msgConfig.Name,
        "dbc_file_name": channel.config.DBCFile,
        "raw_can_data": fmt.Sprintf("%02X%02X%02X%02X%02X%02X%02X%02X", 
            frame.Data[0], frame.Data[1], frame.Data[2], frame.Data[3],
            frame.Data[4], frame.Data[5], frame.Data[6], frame.Data[7]),
        "data": signals,
        "units": units,
        "timestamp": time.Now().UnixNano(),
    }
    
    // Publish to ClearBlade Edge
    data, err := json.Marshal(payload)
    if err != nil {
        return fmt.Errorf("failed to marshal message payload: %v", err)
    }
    
    topic := fmt.Sprintf("%s/%s/adapterread", a.topicRoot, channelID)
    if err := a.deviceClient.Publish(topic, data, 0); err != nil {
        return fmt.Errorf("failed to publish to ClearBlade Edge: %v", err)
    }
    
    log.Printf("Published decoded message to %s: %s", topic, string(data))
    return nil
}

// extract32BitSignal handles special 32-bit signal extraction for both OBD2 and J1939
func (a *CANAdapterV2) extract32BitSignal(frame can.Frame, signal *SignalConfig) interface{} {
    var rawValue uint32
    
    // Determine the appropriate byte extraction based on signal properties
    if signal.IsBigEndian {
        if signal.StartBit == 32 {
            // Big-endian 32-bit starting at bit 32 (bytes 4-7)
            rawValue = uint32(frame.Data[4])<<24 | uint32(frame.Data[5])<<16 | uint32(frame.Data[6])<<8 | uint32(frame.Data[7])
            log.Printf("32-bit Debug - Big-endian extraction from bytes 4-7: %v (0x%08X)", rawValue, rawValue)
        } else if signal.StartBit == 0 {
            // Big-endian 32-bit starting at bit 0 (bytes 0-3)
            rawValue = uint32(frame.Data[0])<<24 | uint32(frame.Data[1])<<16 | uint32(frame.Data[2])<<8 | uint32(frame.Data[3])
            log.Printf("32-bit Debug - Big-endian extraction from bytes 0-3: %v (0x%08X)", rawValue, rawValue)
        } else {
            // Other big-endian 32-bit positions - use standard extraction
            rawValue = uint32(frame.Data.UnsignedBitsBigEndian(signal.StartBit, signal.Length))
            log.Printf("32-bit Debug - Standard big-endian extraction: %v (0x%08X)", rawValue, rawValue)
        }
    } else {
        if signal.StartBit == 31 {
            // Little-endian 32-bit starting at bit 31 (OBD2 format)
            rawValue = uint32(frame.Data[3])<<24 | uint32(frame.Data[2])<<16 | uint32(frame.Data[1])<<8 | uint32(frame.Data[0])
            log.Printf("32-bit Debug - Little-endian extraction from bytes 3-0: %v (0x%08X)", rawValue, rawValue)
        } else if signal.StartBit == 0 {
            // Little-endian 32-bit starting at bit 0
            rawValue = uint32(frame.Data[3])<<24 | uint32(frame.Data[2])<<16 | uint32(frame.Data[1])<<8 | uint32(frame.Data[0])
            log.Printf("32-bit Debug - Little-endian extraction from bytes 3-0: %v (0x%08X)", rawValue, rawValue)
        } else {
            // Other little-endian 32-bit positions - use standard extraction
            rawValue = uint32(frame.Data.UnsignedBitsLittleEndian(signal.StartBit, signal.Length))
            log.Printf("32-bit Debug - Standard little-endian extraction: %v (0x%08X)", rawValue, rawValue)
        }
    }
    
    // Handle signed vs unsigned
    if signal.IsSigned {
        return int64(int32(rawValue))
    } else {
        return uint64(rawValue)
    }
}

// applyScaling applies factor and offset to a signal value
func (a *CANAdapterV2) applyScaling(value interface{}, factor, offset float64) interface{} {
    // Handle various integer types
    var floatValue float64
    switch v := value.(type) {
    case uint64:
        floatValue = float64(v)
    case int64:
        floatValue = float64(v)
    case uint32:
        floatValue = float64(v)
    case int32:
        floatValue = float64(v)
    case uint16:
        floatValue = float64(v)
    case int16:
        floatValue = float64(v)
    case uint8:
        floatValue = float64(v)
    case int8:
        floatValue = float64(v)
    case float64:
        floatValue = v
    case float32:
        floatValue = float64(v)
    default:
        log.Printf("Warning: Unknown value type for scaling: %T", value)
        floatValue = float64(v.(int64)) // fallback
    }
    
    return floatValue*factor + offset
}

// createReadableSignalName creates a human-readable signal name based on DBC file type
func (a *CANAdapterV2) createReadableSignalName(canID uint32, originalName string, signal *SignalConfig, dbcFileName string) string {
    // Determine if this is an OBD2 or J1939 DBC file based on filename
    isOBD2 := strings.Contains(strings.ToLower(dbcFileName), "obd2")
    isJ1939 := strings.Contains(strings.ToLower(dbcFileName), "j1939")
    
    if isOBD2 {
        // For OBD2 messages, create descriptive names based on signal properties
        // Use the original signal name from DBC, but add OBD2 prefix for clarity
        return fmt.Sprintf("S1_PID_%s", strings.ReplaceAll(originalName, "_", ""))
    } else if isJ1939 {
        // For J1939 messages, use the original signal name directly
        return originalName
    } else {
        // For other message types, use the original name
        return originalName
    }
} 