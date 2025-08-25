package alias

import (
	"fmt"
	"path"
	"strings"

	"github.com/ssoor/protoc-gen-gostruct/internal/config"
	"google.golang.org/protobuf/types/descriptorpb"
)

// Manager 包别名管理器
type Manager struct {
	opts           *config.Options
	aliasMap       map[string]string // 导入路径 -> 别名
	reverseMap     map[string]string // 别名 -> 导入路径
	usedAliases    map[string]bool   // 已使用的别名
	counter        int               // 别名计数器，用于生成唯一别名
	pbPackageAlias string            // 用户配置的protobuf包别名
}

// NewManager 创建新的包别名管理器
func NewManager(opts *config.Options) *Manager {
	return &Manager{
		opts:           opts,
		aliasMap:       make(map[string]string),
		reverseMap:     make(map[string]string),
		usedAliases:    make(map[string]bool),
		counter:        0,
		pbPackageAlias: "",
	}
}

// SetPbPackageAlias 设置protobuf包别名
func (m *Manager) SetPbPackageAlias(alias string) {
	m.pbPackageAlias = alias
}

// GetAlias 获取导入路径的别名
func (m *Manager) GetAlias(importPath string) string {
	if alias, exists := m.aliasMap[importPath]; exists {
		return alias
	}
	return ""
}

type Import int

const (
	ImportTime Import = iota
	ImportFmt
	ImportPbTime
)

// AddImport 添加导入并返回别名
func (m *Manager) AddImport(i Import) {
	switch i {
	case ImportFmt:
		m.AddCustomImport(`"fmt"`, "fmt")
	case ImportTime:
		m.AddCustomImport(m.opts.TimeImportPath, "time")
	case ImportPbTime:
		m.AddCustomImport(`"google.golang.org/protobuf/types/known/timestamppb"`, "timestamppb")
	}
}

// AddCustomImport 添加导入并返回别名
func (m *Manager) AddCustomImport(path string, preferredAlias string) string {
	// 如果已经存在，直接返回
	if alias, exists := m.aliasMap[path]; exists {
		return alias
	}

	// 生成别名
	alias := m.generateAlias(path, preferredAlias)

	// 记录映射关系
	m.aliasMap[path] = alias
	m.reverseMap[alias] = path
	m.usedAliases[alias] = true

	return alias
}

// GetImports 获取所有导入语句
func (m *Manager) GetImports() []string {
	var imports []string
	for importPath, alias := range m.aliasMap {
		if importPath == "" {
			continue
		}

		if importPath[0] != '"' {
			importPath = fmt.Sprintf(`"%s"`, importPath)
		}

		if alias == m.extractPackageNameFromPath(importPath) {
			imports = append(imports, fmt.Sprintf("%s %s", alias, importPath))
		} else {
			// 需要显式别名
			imports = append(imports, fmt.Sprintf("%s %s", alias, importPath))
		}
	}
	return imports
}

// generateAlias 生成包别名
func (m *Manager) generateAlias(importPath string, preferredAlias string) string {
	// 1. 如果有首选别名且未被使用，直接使用
	if preferredAlias != "" && !m.usedAliases[preferredAlias] {
		return preferredAlias
	}

	// 2. 从导入路径提取包名作为别名
	baseAlias := m.extractPackageNameFromPath(importPath)
	if baseAlias == "" {
		baseAlias = "pkg"
	}

	// 3. 如果基础别名未被使用，直接使用
	if !m.usedAliases[baseAlias] {
		return baseAlias
	}

	// 4. 生成唯一别名
	return m.generateUniqueAlias(baseAlias)
}

// extractPackageNameFromPath 从导入路径提取包名
func (m *Manager) extractPackageNameFromPath(importPath string) string {
	// 移除引号
	importPath = strings.Trim(importPath, `"`)

	// 获取路径的最后一部分
	baseName := path.Base(importPath)

	// 处理版本号等后缀
	if idx := strings.Index(baseName, ";"); idx != -1 {
		baseName = baseName[idx+1:]
	}

	// 处理特殊字符
	baseName = strings.ReplaceAll(baseName, "-", "_")
	baseName = strings.ReplaceAll(baseName, ".", "_")

	return baseName
}

// generateUniqueAlias 生成唯一别名
func (m *Manager) generateUniqueAlias(baseAlias string) string {
	for {
		m.counter++
		alias := fmt.Sprintf("%s%d", baseAlias, m.counter)
		if !m.usedAliases[alias] {
			return alias
		}
	}
}

// Clear 清空所有别名
func (m *Manager) Clear() {
	m.aliasMap = make(map[string]string)
	m.reverseMap = make(map[string]string)
	m.usedAliases = make(map[string]bool)
	m.counter = 0
}

// GetProtobufAlias 获取protobuf类型的别名
func (m *Manager) GetProtobufAlias(file *descriptorpb.FileDescriptorProto, typeName string) string {
	// 首先检查是否有用户配置的别名
	if m.pbPackageAlias != "" {
		// 使用用户配置的别名，需要添加导入
		if file != nil && file.Options != nil && file.Options.GoPackage != nil {
			goPackage := file.GetOptions().GetGoPackage()
			importPath := m.extractOriginalPackageName(goPackage)
			if importPath != "" {
				m.AddCustomImport(fmt.Sprintf(`"%s"`, importPath), m.pbPackageAlias)
				return m.pbPackageAlias
			}
		}
		return m.pbPackageAlias
	}

	// 尝试从go_package中提取别名
	if file != nil && file.Options != nil && file.Options.GoPackage != nil {
		goPackage := file.GetOptions().GetGoPackage()
		if alias := m.extractAliasFromGoPackage(goPackage); alias != "" {
			// 从go_package中提取到别名，添加导入并返回别名
			importPath := m.extractOriginalPackageName(goPackage)
			m.AddCustomImport(fmt.Sprintf(`"%s"`, importPath), alias)
			return alias
		}

		// 如果go_package没有指定别名，使用导入包的最后一个元素作为别名
		importPath := m.extractOriginalPackageName(goPackage)
		if importPath != "" {
			parts := strings.Split(importPath, "/")
			alias := parts[len(parts)-1]
			// 确保别名是有效的Go标识符
			alias = m.sanitizeAlias(alias)
			m.AddCustomImport(fmt.Sprintf(`"%s"`, importPath), alias)
			return alias
		}
	}

	// 默认返回空字符串
	return ""
}

// extractAliasFromGoPackage 从go_package选项中提取别名
func (m *Manager) extractAliasFromGoPackage(goPackage string) string {
	if goPackage == "" {
		return ""
	}

	// 如果go_package包含分号，分号后的部分是包别名
	if idx := strings.Index(goPackage, ";"); idx != -1 {
		return goPackage[idx+1:]
	}

	return ""
}

// extractOriginalPackageName 从原始go_package路径中提取导入路径
func (m *Manager) extractOriginalPackageName(goPackage string) string {
	if goPackage == "" {
		return ""
	}

	// 如果go_package包含分号，取分号前的部分
	if idx := strings.Index(goPackage, ";"); idx != -1 {
		goPackage = goPackage[:idx]
	}

	return goPackage
}

// sanitizeAlias 确保别名是有效的Go标识符
func (m *Manager) sanitizeAlias(alias string) string {
	// 替换特殊字符
	alias = strings.ReplaceAll(alias, "-", "_")
	alias = strings.ReplaceAll(alias, ".", "_")

	// 确保以字母开头
	if len(alias) > 0 && (alias[0] >= '0' && alias[0] <= '9') {
		alias = "pkg_" + alias
	}

	return alias
}
