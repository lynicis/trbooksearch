package cmd

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"
)

var appVersion = "dev"

func SetVersionInfo(version string) {
	appVersion = version
}

var rootCmd = &cobra.Command{
	Use:   "trbooksearch",
	Short: "Türk kitap sitelerinde fiyat karşılaştırma aracı",
	Long: `trbooksearch - Türkiye'deki kitap sitelerinde arama yaparak
ikinci el ve yeni kitap fiyatlarını karşılaştırmanızı sağlar.

Kaynakların destek durumu, erişim izinleri ve gereken kurulumlar için:
  trbooksearch doctor

Firecrawl API anahtarını ayarlamak için:
  trbooksearch set-api-key <anahtar>`,
}

func init() {
	rootCmd.AddCommand(&cobra.Command{
		Use:   "version",
		Short: "Sürüm bilgilerini göster",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Printf("trbooksearch %s\n", appVersion)
		},
	})
}

func Execute() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := rootCmd.ExecuteContext(ctx)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
