# Import an existing Dynamic Omni Gateway cluster.
#
#   1. Uncomment one block below.
#   2. Replace the placeholders.
#   3. Run terraform apply, or:
#        terraform import anypoint_managed_omni_gateway_cluster.imported <environment_id>/<cluster_id>
#        terraform import anypoint_managed_omni_gateway_cluster.imported <organization_id>/<environment_id>/<cluster_id>
#   4. Run terraform plan and align the resource with the imported values.
#
# Root org:  <environment_id>/<cluster_id>
# Sub-org:   <organization_id>/<environment_id>/<cluster_id>

# import {
#   to = anypoint_managed_omni_gateway_cluster.imported
#   id = "<environment_id>/<cluster_id>"
# }
#
# resource "anypoint_managed_omni_gateway_cluster" "imported" {
#   name            = "<cluster_name>"
#   environment_id  = "<environment_id>"
#   target_id       = "<target_id>"
#   runtime_version = "<runtime_version>"
#
#   ingress = {
#     last_mile_security  = false
#     forward_ssl_session = false
#   }
#
#   egress = {
#     enabled = false
#   }
#
#   runtime_configuration = jsonencode({})
#
#   sharing = {
#     rules = []
#   }
# }
