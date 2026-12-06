# Delta: code-call-graph

## MODIFIED Requirements

### Requirement: Test declarations type only same-package internal test callers

Only the local-typing lookup in a same-package internal test, and the implementer match of a type such a test
declares, SHALL consult that directory's same-package test declarations, for locals including a directly declared
field of an explicitly typed parameter. A call's final method SHALL resolve in the production method table.
Changes to test declarations SHALL leave every production caller's targets identical. File-name build constraints
SHALL be judged with a trailing `_test` removed.

#### Scenario: A test helper's result types a test caller

- **GIVEN** `func connectedRequestClient(t *testing.T) *Client` in `request_handler_root_test.go` (`package
  natsclient`)
- **WHEN** a sibling internal test calls `c := connectedRequestClient(t)` then `c.SubscribeForRequests()`
- **THEN** that call resolves to `Client`'s `SubscribeForRequests`

#### Scenario: A test struct's field types a test caller

- **GIVEN** `type tableClient struct{ c *Client }` in an internal test file
- **WHEN** `func runTableOp(t *testing.T, tc *tableClient)` in an internal test calls `c := tc.c` then
  `c.SubscribeForRequests()`
- **THEN** that call resolves to `Client`'s `SubscribeForRequests`

#### Scenario: Test declarations never change production targets

- **GIVEN** a production function `NewStore` and a production caller `s, _ := NewStore(); s.Get()`
- **WHEN** an internal test file also declares a competing `NewStore`, or `helper_linux_test.go` declares one, in
  either parse order
- **THEN** the production caller's targets equal the literal set expected without the test file, an internal test
  caller of `NewStore` gets no edge, and an external `package p_test` caller gets none from test declarations

