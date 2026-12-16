package examples

// The mocks under mock/ are ignored by git, so no committed file imports gomock. Without this
// import, go mod tidy drops go.uber.org/mock from go.mod, and make gen_samples then fails to build
// the mocks that it generates. go mod tidy reads test files too.
import _ "go.uber.org/mock/gomock"
