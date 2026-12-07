package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"

	"github.com/dounx/cat/plugins/internal/mailtest"
)

func main() {
	imap := flag.String("imap", "127.0.0.1:1143", "address of the IMAP server")
	smtp := flag.String("smtp", "127.0.0.1:1025", "address of the SMTP server")
	user := flag.String("user", "cat@mail.test", "the mailbox's address, and its login name")
	password := flag.String("password", "secret", "its password")
	flag.Parse()
	s, err := mailtest.Start(*imap, *smtp, *user, *password)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("mailbox %s (password %s): IMAP %s, SMTP %s, neither encrypted\n", *user, *password, s.IMAP, s.SMTP)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	<-stop
	s.Close()
}
