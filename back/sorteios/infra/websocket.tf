resource "aws_apigatewayv2_api" "sorteios" {
  name                       = "mundocolore-sorteios-ws"
  protocol_type              = "WEBSOCKET"
  route_selection_expression = "$request.body.action"
}
resource "aws_apigatewayv2_integration" "sorteios" {
  api_id               = aws_apigatewayv2_api.sorteios.id
  integration_type     = "AWS_PROXY"
  integration_method   = "POST"
  integration_uri      = aws_lambda_function.sorteios.invoke_arn
  timeout_milliseconds = 10000
}
resource "aws_apigatewayv2_route" "sorteios" {
  for_each           = toset(["$connect", "$disconnect", "$default", "hello", "presence", "chat.send"])
  api_id             = aws_apigatewayv2_api.sorteios.id
  route_key          = each.value
  authorization_type = "NONE"
  target             = "integrations/${aws_apigatewayv2_integration.sorteios.id}"
}
resource "aws_apigatewayv2_deployment" "sorteios" {
  api_id = aws_apigatewayv2_api.sorteios.id
  triggers = {
    redeployment = sha1(jsonencode([aws_apigatewayv2_integration.sorteios, aws_apigatewayv2_route.sorteios]))
  }
  lifecycle { create_before_destroy = true }
  depends_on = [aws_apigatewayv2_route.sorteios]
}
resource "aws_apigatewayv2_stage" "sorteios" {
  api_id        = aws_apigatewayv2_api.sorteios.id
  name          = var.websocket_stage
  deployment_id = aws_apigatewayv2_deployment.sorteios.id
  default_route_settings {
    throttling_rate_limit  = 100
    throttling_burst_limit = 300
  }
}
resource "aws_lambda_permission" "websocket" {
  statement_id  = "SorteiosWebSocket"
  action        = "lambda:InvokeFunction"
  function_name = aws_lambda_function.sorteios.function_name
  principal     = "apigateway.amazonaws.com"
  source_arn    = "${aws_apigatewayv2_api.sorteios.execution_arn}/*/*"
}
