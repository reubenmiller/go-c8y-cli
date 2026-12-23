package mqtt

import (
	"context"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/mqtt"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/stream"
	"github.com/spf13/cobra"
)

// DeviceFlags are the flags of a command of another group which connects as a
// device, e.g. "c8y smartrest send"
type DeviceFlags struct {
	conn connFlags
}

// AddDeviceFlags adds the connection flags to a command
func AddDeviceFlags(cmd *cobra.Command, flags *DeviceFlags) {
	addConnectionFlags(cmd, &flags.conn, "core")
}

// Device publishes and subscribes as a device, over the shared connection of its
// client ID. It protects real devices and asks for confirmation like
// "c8y mqtt publish".
type Device struct {
	p *publisher
}

// NewDevice checks the flags. It does not connect.
func NewDevice(cmd *cobra.Command, f *cmdutil.Factory, flags DeviceFlags) (*Device, error) {
	if err := requireClientID(flags.conn.clientID); err != nil {
		return nil, err
	}
	t, err := newTarget(cmd, f, flags.conn, flags.conn.endpoint)
	if err != nil {
		return nil, err
	}
	return &Device{p: &publisher{t: t}}, nil
}

// DryRun is true when nothing is to be sent
func (d *Device) DryRun() bool {
	return d.p.t.cfg.ShouldUseDryRun(d.p.t.cmd.CommandPath())
}

// PrintDryRun prints the message which would be published
func (d *Device) PrintDryRun(msg mqtt.Message) {
	printDryRun(d.p.t, "PUBLISH", newPublishedDoc(msg.Topic, msg.Payload, msg.QoS))
}

// Open joins the open connection of the client ID, or connects. subscribe is
// set when the command is going to subscribe.
func (d *Device) Open(ctx context.Context, r *c8ystream.Runner, subscribe bool) error {
	d.p.needSubscribe, d.p.quiet = subscribe, true
	return d.p.open(ctx, r)
}

// Publish asks for confirmation when needed, and publishes the message
func (d *Device) Publish(ctx context.Context, msg mqtt.Message) error {
	if err := d.p.confirm(msg); err != nil {
		return err
	}
	if err := d.p.publish(ctx, msg); err != nil {
		return commandError(err)
	}
	d.p.sent++
	return nil
}

// Subscribe receives the messages of a topic until ctx ends
func (d *Device) Subscribe(ctx context.Context, topic string) (*stream.Stream[mqtt.Message], error) {
	s := d.p.client.Subscribe(ctx, topic)
	if err := s.Err(); err != nil {
		return nil, commandError(err)
	}
	return s, nil
}

// Done is closed when the connection ends
func (d *Device) Done() <-chan struct{} { return d.p.client.Done() }

// Err is why the connection ended
func (d *Device) Err() error { return commandError(d.p.client.Err()) }

// Close leaves the connection
func (d *Device) Close() { d.p.close() }
