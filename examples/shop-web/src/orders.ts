export async function orderStatus(id: string): Promise<string> {
  const response = await fetch(`http://localhost:8080/orders/${id}`);
  return response.text();
}

export async function cancelOrder(id: string): Promise<boolean> {
  const response = await fetch(`http://localhost:8080/orders/${id}/cancel`, { method: "POST" });
  return response.ok;
}
