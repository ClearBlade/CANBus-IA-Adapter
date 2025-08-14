package main

import (
    "bufio"
    "fmt"
    "os"
    "regexp"
    "strconv"
    "strings"
)

// Regular expressions for parsing DBC file
var (
    messageRegex = regexp.MustCompile(`BO_ (\d+) (\w+): (\d+) (\w+)`)
    signalRegex  = regexp.MustCompile(`\s*SG_ (\w+) : (\d+)\|(\d+)@([01])([-+]) \(([0-9.+-]+),([0-9.+-]+)\) \[([0-9.+-]+)\|([0-9.+-]+)\] "([^"]*)" (.*)`)
)

// parseDBCFile parses a DBC file and returns a DBCConfig
func parseDBCFile(path string) (*DBCConfig, error) {
    file, err := os.Open(path)
    if err != nil {
        return nil, fmt.Errorf("failed to open DBC file: %v", err)
    }
    defer file.Close()

    config := &DBCConfig{
        Messages: make(map[uint32]*MessageConfig),
    }

    var currentMessage *MessageConfig
    scanner := bufio.NewScanner(file)
    
    for scanner.Scan() {
        line := scanner.Text()
        
        // Skip empty lines and comments
        if len(strings.TrimSpace(line)) == 0 || strings.HasPrefix(line, "//") {
            continue
        }
        
        // Parse message definition
        if strings.HasPrefix(line, "BO_") {
            matches := messageRegex.FindStringSubmatch(line)
            if matches == nil {
                continue
            }
            
            id, _ := strconv.ParseUint(matches[1], 10, 32)
            length, _ := strconv.ParseUint(matches[3], 10, 8)
            
            currentMessage = &MessageConfig{
                ID:      uint32(id),
                Name:    matches[2],
                Length:  uint8(length),
                Signals: make(map[string]*SignalConfig),
            }
            config.Messages[uint32(id)] = currentMessage
            continue
        }
        
        // Parse signal definition
        if strings.HasPrefix(strings.TrimSpace(line), "SG_") && currentMessage != nil {
            matches := signalRegex.FindStringSubmatch(line)
            if matches == nil {
                continue
            }
            
            startBit, _ := strconv.ParseUint(matches[2], 10, 8)
            length, _ := strconv.ParseUint(matches[3], 10, 8)
            
            // Parse endianness: @1 = big-endian, @0 = little-endian
            isBigEndian := matches[4] == "1"
            
            // Parse signed/unsigned: + = unsigned, - = signed
            isSigned := matches[5] == "-"
            
            factor, _ := strconv.ParseFloat(matches[6], 64)
            offset, _ := strconv.ParseFloat(matches[7], 64)
            
            signal := &SignalConfig{
                Name:       matches[1],
                StartBit:  uint8(startBit),
                Length:    uint8(length),
                Factor:    factor,
                Offset:    offset,
                IsBigEndian: isBigEndian,
                IsSigned:    isSigned,
                Unit:      matches[10],
            }
            currentMessage.Signals[signal.Name] = signal
        }
    }

    if err := scanner.Err(); err != nil {
        return nil, fmt.Errorf("error reading DBC file: %v", err)
    }

    return config, nil
} 