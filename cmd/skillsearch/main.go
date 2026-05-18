// cmd/skillsearch/main.go — CLI entry point for the skill search engine.
// Mirrors memory/skill_search/skill_search/__main__.py.
//
// Usage:
//
//	skillsearch <query>
//	skillsearch --top 5 <query>
//	skillsearch --json <query>
//	skillsearch --stats
//	skillsearch --env
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/go-GenericAgent/go-GenericAgent/internal/memory/skillsearch"
)

func main() {
	top := flag.Int("top", 10, "返回结果数")
	category := flag.String("category", "", "限定类别")
	useJSON := flag.Bool("json", false, "JSON 格式输出")
	showEnv := flag.Bool("env", false, "仅显示检测到的环境信息")
	showStats := flag.Bool("stats", false, "显示索引统计信息")
	apiURL := flag.String("api-url", "", "指定 API 地址 (或 SKILL_SEARCH_API 环境变量)")
	flag.Parse()

	if *apiURL != "" {
		os.Setenv("SKILL_SEARCH_API", *apiURL)
	}

	if *showStats {
		stats, err := skillsearch.GetStats(nil)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		if *useJSON {
			b, _ := json.MarshalIndent(stats, "", "  ")
			fmt.Println(string(b))
		} else {
			fmt.Printf("📊 索引统计:\n  总 skill 数: %v\n  类别: %v\n",
				stats["total_skills"], stats["categories"])
		}
		return
	}

	env := skillsearch.DetectEnvironment()

	if *showEnv {
		if *useJSON {
			b, _ := json.MarshalIndent(env, "", "  ")
			fmt.Println(string(b))
		} else {
			fmt.Printf("🖥️  环境: OS=%s Shell=%s Runtimes=%s\n",
				env.OS, env.Shell, strings.Join(env.Runtimes, ", "))
		}
		if flag.NArg() == 0 {
			return
		}
	}

	query := strings.Join(flag.Args(), " ")
	if query == "" {
		flag.Usage()
		os.Exit(0)
	}

	results, err := skillsearch.Search(query, skillsearch.SearchOptions{
		Category: *category,
		TopK:     *top,
		Env:      &env,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	if *useJSON {
		b, _ := json.MarshalIndent(results, "", "  ")
		fmt.Println(string(b))
		return
	}

	fmt.Print(skillsearch.FormatResults(results, env, query))
}
