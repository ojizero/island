// Package btrfs creates and deletes btrfs snapshots through the same
// ioctls that `btrfs subvolume snapshot -r` and `btrfs subvolume delete`
// use. Layouts and numbers come from linux/btrfs.h.
package btrfs

import (
	"errors"
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	iocSnapCreateV2 = 0x50009417 // _IOW(0x94, 23, volArgsV2)
	iocSnapDestroy  = 0x5000940f // _IOW(0x94, 15, volArgs)
	subvolReadOnly  = 1 << 1     // BTRFS_SUBVOL_RDONLY
)

// struct btrfs_ioctl_vol_args, 4096 bytes.
type volArgs struct {
	fd   int64
	name [4088]byte
}

// struct btrfs_ioctl_vol_args_v2, 4096 bytes.
type volArgsV2 struct {
	fd      int64
	transid uint64
	flags   uint64
	unused  [4]uint64
	name    [4040]byte
}

// Snapshot creates a read-only snapshot of the subvolume src, named
// name, in the folder dir.
func Snapshot(src, dir, name string) error {
	s, err := openDir(src)
	if err != nil {
		return err
	}
	defer unix.Close(s)
	d, err := openDir(dir)
	if err != nil {
		return err
	}
	defer unix.Close(d)

	args := volArgsV2{fd: int64(s), flags: subvolReadOnly}
	copy(args.name[:], name)
	if err := ioctl(d, iocSnapCreateV2, unsafe.Pointer(&args)); err != nil {
		return fmt.Errorf("snapshot %s to %s/%s: %w", src, dir, name, err)
	}
	return nil
}

// Delete deletes the subvolume name in the folder dir. It does nothing
// when name does not exist.
func Delete(dir, name string) error {
	if _, err := os.Lstat(dir + "/" + name); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	d, err := openDir(dir)
	if err != nil {
		return err
	}
	defer unix.Close(d)

	var args volArgs
	copy(args.name[:], name)
	if err := ioctl(d, iocSnapDestroy, unsafe.Pointer(&args)); err != nil {
		return fmt.Errorf("delete %s/%s: %w", dir, name, err)
	}
	return nil
}

func openDir(path string) (int, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, fmt.Errorf("open %s: %w", path, err)
	}
	return fd, nil
}

func ioctl(fd int, req uintptr, arg unsafe.Pointer) error {
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), req, uintptr(arg)); errno != 0 {
		return errno
	}
	return nil
}
