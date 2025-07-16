package main

import (
	"fmt"
	"io"
	"log"
	"os"

	"github.com/piaofutong/protoc-gen-gostruct/internal/codegen"
	"github.com/piaofutong/protoc-gen-gostruct/internal/config"
	"github.com/piaofutong/protoc-gen-gostruct/internal/errors"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/pluginpb"
)

// ProtocPlugin protoc插件接口
type ProtocPlugin interface {
	Generate(req *pluginpb.CodeGeneratorRequest) (*pluginpb.CodeGeneratorResponse, error)
}

// GoStructPlugin Go结构体生成插件
type GoStructPlugin struct{}

// NewGoStructPlugin 创建新的Go结构体生成插件
func NewGoStructPlugin() *GoStructPlugin {
	return &GoStructPlugin{}
}

// Generate 实现ProtocPlugin接口
func (p *GoStructPlugin) Generate(req *pluginpb.CodeGeneratorRequest) (*pluginpb.CodeGeneratorResponse, error) {
	// 解析配置
	cfg, err := config.ParseFromParameter(req.GetParameter())
	if err != nil {
		return nil, errors.WrapConfigError("failed to parse configuration", err)
	}

	// 创建代码生成器
	generator := codegen.NewGenerator(cfg)

	// 生成代码
	resp, err := generator.Generate(req)
	if err != nil {
		return nil, errors.WrapGenerationError("failed to generate code", err)
	}

	return resp, nil
}

// runPlugin 运行插件
func runPlugin(plugin ProtocPlugin) error {
	// 从标准输入读取请求
	req, err := readRequest()
	if err != nil {
		return fmt.Errorf("failed to read request: %w", err)
	}

	// 生成代码
	resp, err := plugin.Generate(req)
	if err != nil {
		return fmt.Errorf("failed to generate code: %w", err)
	}

	// 将响应写入标准输出
	return writeResponse(resp)
}

// readRequest 从标准输入读取protoc请求
func readRequest() (*pluginpb.CodeGeneratorRequest, error) {
	reqBytes, err := io.ReadAll(os.Stdin)
	if err != nil {
		return nil, err
	}

	var req pluginpb.CodeGeneratorRequest
	if err := proto.Unmarshal(reqBytes, &req); err != nil {
		return nil, err
	}

	return &req, nil
}

// writeResponse 将响应写入标准输出
func writeResponse(resp *pluginpb.CodeGeneratorResponse) error {
	outBytes, err := proto.Marshal(resp)
	if err != nil {
		return err
	}

	_, err = os.Stdout.Write(outBytes)
	return err
}

func main() {
	plugin := NewGoStructPlugin()
	if err := runPlugin(plugin); err != nil {
		log.Fatal(err)
	}
}
