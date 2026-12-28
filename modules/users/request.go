package users

type UserRequest struct {
	Name     string `json:"name" binding:"required"`
	Email    string `json:"email" binding:"required,email"`
	Password string `json:"password" binding:"required,min=6"`
}

// UpdateUserRequest adalah DTO allowlist untuk pembaruan akun umum.
// Perubahan email dan password sengaja dipisahkan ke flow terverifikasi masing-masing.
type UpdateUserRequest struct {
	Name string `json:"name" binding:"required,min=1,max=100"`
}

type ChangePasswordRequest struct {
	OldPassword     string `json:"old_password" binding:"required"`
	NewPassword     string `json:"new_password" binding:"required,min=6"`
	ConfirmPassword string `json:"confirm_password" binding:"required,min=6"`
}

type RequestEmailChangeRequest struct {
	NewEmail        string `json:"new_email" binding:"required,email"`
	CurrentPassword string `json:"current_password" binding:"required"`
}

type ConfirmEmailChangeRequest struct {
	Token string `json:"token" binding:"required"`
}
