package cli

import (
	"fmt"
	"strconv"
	"strings"
)

// Options holds all parsed CLI arguments matching node-gdrive v3 flags 1:1.
type Options struct {
	List           bool
	Backup         []string
	Download       string
	Output         string
	ZipSet         bool
	ZipName        string
	Replace        bool
	Create         bool
	Folder         string
	Delete         []string
	KeepLast       int
	KeepLastSet    bool
	DB             string
	DBURL          string
	DBFormat       string
	MySQL          bool
	Stdin          bool
	Name           string
	Encrypt        bool
	Exclude        []string
	DryRun         bool
	DriveID        string
	ServiceAccount string
	JSON           bool
	Quiet          bool
	Update         bool
	Version        bool
	Help           bool
	HasAny         bool
}

// ParseArgs parses CLI arguments with full compatibility with v3 command-line-args,
// including positional backup files, repeatable flags (-b, -d, --exclude), and
// optional argument for -z/--zip (both "-z -f backups" and "-z out.zip -f backups").
func ParseArgs(argv []string) (Options, error) {
	var opts Options
	if len(argv) == 0 {
		return opts, nil
	}
	opts.HasAny = true

	nextVal := func(i *int, flagName string) (string, error) {
		if *i+1 >= len(argv) {
			return "", fmt.Errorf("option %s requires a value", flagName)
		}
		*i++
		return argv[*i], nil
	}

	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		if arg == "--" {
			opts.Backup = append(opts.Backup, argv[i+1:]...)
			break
		}

		// Handle --flag=value form.
		name := arg
		hasInlineVal := false
		inlineVal := ""
		if strings.HasPrefix(arg, "--") {
			if eq := strings.IndexByte(arg, '='); eq != -1 {
				name = arg[:eq]
				inlineVal = arg[eq+1:]
				hasInlineVal = true
			}
		}

		getVal := func(flagName string) (string, error) {
			if hasInlineVal {
				return inlineVal, nil
			}
			return nextVal(&i, flagName)
		}

		switch name {
		case "-l", "--list":
			opts.List = true
		case "-b", "--backup":
			v, err := getVal(name)
			if err != nil {
				return opts, err
			}
			opts.Backup = append(opts.Backup, v)
		case "--download":
			v, err := getVal(name)
			if err != nil {
				return opts, err
			}
			opts.Download = v
		case "-o", "--output":
			v, err := getVal(name)
			if err != nil {
				return opts, err
			}
			opts.Output = v
		case "-z", "--zip":
			opts.ZipSet = true
			if hasInlineVal {
				opts.ZipName = inlineVal
			} else if i+1 < len(argv) && !strings.HasPrefix(argv[i+1], "-") {
				i++
				opts.ZipName = argv[i]
			}
		case "-r", "--replace":
			opts.Replace = true
		case "-c", "--create":
			opts.Create = true
		case "-f", "--folder":
			v, err := getVal(name)
			if err != nil {
				return opts, err
			}
			opts.Folder = v
		case "-d", "--delete":
			v, err := getVal(name)
			if err != nil {
				return opts, err
			}
			opts.Delete = append(opts.Delete, v)
		case "--keep-last":
			v, err := getVal(name)
			if err != nil {
				return opts, err
			}
			n, convErr := strconv.Atoi(v)
			if convErr != nil || n < 0 {
				return opts, fmt.Errorf("invalid --keep-last value %q: expected a non-negative integer", v)
			}
			opts.KeepLast = n
			opts.KeepLastSet = true
		case "--db":
			v, err := getVal(name)
			if err != nil {
				return opts, err
			}
			opts.DB = v
		case "--db-url":
			v, err := getVal(name)
			if err != nil {
				return opts, err
			}
			opts.DBURL = v
		case "--db-format":
			v, err := getVal(name)
			if err != nil {
				return opts, err
			}
			opts.DBFormat = v
		case "-m", "--mysql":
			opts.MySQL = true
		case "--stdin":
			opts.Stdin = true
		case "--name":
			v, err := getVal(name)
			if err != nil {
				return opts, err
			}
			opts.Name = v
		case "--encrypt":
			opts.Encrypt = true
		case "--exclude":
			v, err := getVal(name)
			if err != nil {
				return opts, err
			}
			opts.Exclude = append(opts.Exclude, v)
		case "--dry-run":
			opts.DryRun = true
		case "--drive-id":
			v, err := getVal(name)
			if err != nil {
				return opts, err
			}
			opts.DriveID = v
		case "--service-account":
			v, err := getVal(name)
			if err != nil {
				return opts, err
			}
			opts.ServiceAccount = v
		case "--json":
			opts.JSON = true
		case "-q", "--quiet":
			opts.Quiet = true
		case "-u", "--update":
			opts.Update = true
		case "-v", "--version":
			opts.Version = true
		case "-h", "--help":
			opts.Help = true
		default:
			if strings.HasPrefix(arg, "-") {
				return opts, fmt.Errorf("unknown option: %s", arg)
			}
			// Positional default arguments map to --backup (matching v3 defaultOption).
			opts.Backup = append(opts.Backup, arg)
		}
	}

	if opts.Stdin && opts.Name == "" {
		return opts, fmt.Errorf("option --stdin requires --name <filename>")
	}

	return opts, nil
}
