output "key_arn" {
  description = "ARN of the customer managed key. Other units encrypt with this."
  value       = aws_kms_key.this.arn
}

output "key_id" {
  description = "Key id. Not an account id."
  value       = aws_kms_key.this.key_id
}

output "alias_name" {
  description = "Alias WP1b and WP1c can reference without copying the key ARN."
  value       = aws_kms_alias.this.name
}
