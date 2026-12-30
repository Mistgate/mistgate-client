package users

import "strconv"

// The accounts of people on macOS: those below 500 are the system's own, and the top half of the numbers holds its
// special ones ("nobody" is -2).
const (
	firstUID = 500
	lastUID  = 1<<31 - 1
)

// ValidUID says whether a macOS user id can be a person's account.
func ValidUID(uid uint32) bool { return uid >= firstUID && uid <= lastUID }

// ParseUID reads the user id of a person's account, as `id -u` prints it.
func ParseUID(value string) (uint32, bool) {
	uid, err := strconv.ParseUint(value, 10, 32)
	if err != nil || strconv.FormatUint(uid, 10) != value || !ValidUID(uint32(uid)) {
		return 0, false
	}
	return uint32(uid), true
}
