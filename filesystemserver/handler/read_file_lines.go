package handler

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
)

func (fs *FilesystemHandler) HandleReadFileLines(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	path, err := request.RequireString("path")
	if err != nil {
		return nil, err
	}

	startFloat, err := request.RequireFloat("start_line")
	if err != nil {
		return nil, err
	}
	startLine := int(startFloat)

	// end_line is optional; 0 (the default when omitted) means "to end of file".
	endLine := 0
	if endFloat, err := request.RequireFloat("end_line"); err == nil {
		endLine = int(endFloat)
	}

	// number_lines is optional and defaults to true.
	numberLines := true
	if numParam, err := request.RequireBool("number_lines"); err == nil {
		numberLines = numParam
	}

	if startLine < 1 {
		return &mcp.CallToolResult{
			Content: []mcp.Content{
				mcp.TextContent{
					Type: "text",
					Text: "Error: start_line must be 1 or greater (lines are 1-indexed)",
				},
			},
			IsError: true,
		}, nil
	}

	if endLine != 0 && endLine < startLine {
		return &mcp.CallToolResult{
			Content: []mcp.Content{
				mcp.TextContent{
					Type: "text",
					Text: fmt.Sprintf("Error: end_line (%d) must be greater than or equal to start_line (%d)", endLine, startLine),
				},
			},
			IsError: true,
		}, nil
	}

	validPath, err := fs.validatePath(path)
	if err != nil {
		return &mcp.CallToolResult{
			Content: []mcp.Content{
				mcp.TextContent{
					Type: "text",
					Text: fmt.Sprintf("Error: %v", err),
				},
			},
			IsError: true,
		}, nil
	}

	info, err := os.Stat(validPath)
	if err != nil {
		return &mcp.CallToolResult{
			Content: []mcp.Content{
				mcp.TextContent{
					Type: "text",
					Text: fmt.Sprintf("Error: %v", err),
				},
			},
			IsError: true,
		}, nil
	}

	if info.IsDir() {
		return &mcp.CallToolResult{
			Content: []mcp.Content{
				mcp.TextContent{
					Type: "text",
					Text: fmt.Sprintf("Error: %s is a directory, not a file", validPath),
				},
			},
			IsError: true,
		}, nil
	}

	// Only text files make sense for line-based reads.
	mimeType := detectMimeType(validPath)
	if !isTextFile(mimeType) {
		return &mcp.CallToolResult{
			Content: []mcp.Content{
				mcp.TextContent{
					Type: "text",
					Text: fmt.Sprintf("Error: read_file_lines only supports text files; %s appears to be %s", validPath, mimeType),
				},
			},
			IsError: true,
		}, nil
	}

	file, err := os.Open(validPath)
	if err != nil {
		return &mcp.CallToolResult{
			Content: []mcp.Content{
				mcp.TextContent{
					Type: "text",
					Text: fmt.Sprintf("Error opening file: %v", err),
				},
			},
			IsError: true,
		}, nil
	}
	defer file.Close()

	// Defensive cap: never return more than MAX_LINE_READ lines in one call,
	// even if a very large end_line (or open-ended range) is requested.
	// capLimited is true when the cap (not the user's end_line) is what bounds
	// the read, so we can distinguish a genuine truncation from normal completion.
	effectiveEnd := endLine
	capLimited := false
	if effectiveEnd == 0 || effectiveEnd-startLine+1 > MAX_LINE_READ {
		effectiveEnd = startLine + MAX_LINE_READ - 1
		capLimited = true
	}

	scanner := bufio.NewScanner(file)
	// Allow long lines (default token limit is 64KB).
	scanner.Buffer(make([]byte, 0, 64*1024), 10*1024*1024)

	var b strings.Builder
	lineNum := 0
	collected := 0
	truncated := false

	for scanner.Scan() {
		lineNum++
		if lineNum < startLine {
			continue
		}
		if lineNum > effectiveEnd {
			// We stopped because we hit effectiveEnd. That's only a real
			// truncation if the cap (not an explicit end_line) set the bound.
			if capLimited {
				truncated = true
			}
			break
		}
		if numberLines {
			fmt.Fprintf(&b, "%d: %s\n", lineNum, scanner.Text())
		} else {
			fmt.Fprintf(&b, "%s\n", scanner.Text())
		}
		collected++
	}

	if err := scanner.Err(); err != nil {
		return &mcp.CallToolResult{
			Content: []mcp.Content{
				mcp.TextContent{
					Type: "text",
					Text: fmt.Sprintf("Error reading file: %v", err),
				},
			},
			IsError: true,
		}, nil
	}

	// startLine beyond the end of the file.
	if collected == 0 {
		return &mcp.CallToolResult{
			Content: []mcp.Content{
				mcp.TextContent{
					Type: "text",
					Text: fmt.Sprintf("No lines returned: start_line %d is beyond the end of the file (%d lines total)", startLine, lineNum),
				},
			},
		}, nil
	}

	result := b.String()
	if truncated {
		result += fmt.Sprintf("\n[truncated: returned %d lines starting at line %d; capped at %d lines per call]\n", collected, startLine, MAX_LINE_READ)
	}

	return &mcp.CallToolResult{
		Content: []mcp.Content{
			mcp.TextContent{
				Type: "text",
				Text: result,
			},
		},
	}, nil
}
