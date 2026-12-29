package completion

import (
	"context"
	"fmt"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/userroles/inventoryroles"
	"github.com/spf13/cobra"
)

// WithInventoryRole inventory role completion
func WithInventoryRole(flagName string, clientFunc ClientFunc) Option {
	return func(cmd *cobra.Command) *cobra.Command {
		_ = cmd.RegisterFlagCompletionFunc(flagName, func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			client, err := clientFunc()
			if err != nil {
				return Message(err)
			}
			items, err := client.UserRoles.Inventory.List(
				context.Background(),
				inventoryroles.ListOptions{
					PaginationOptions: pageSize(2000),
				},
			).Collect()

			if err != nil {
				return Message(err)
			}
			values := []string{}
			pattern := "*" + toComplete + "*"
			for _, item := range items {
				id := item.Get("id").String()
				if toComplete == "" || MatchString(pattern, item.Name()) || MatchString(pattern, id) {
					values = append(values, fmt.Sprintf("%s\tid: %s", item.Name(), id))
				}
			}
			return values, cobra.ShellCompDirectiveNoFileComp
		})
		return cmd
	}
}
